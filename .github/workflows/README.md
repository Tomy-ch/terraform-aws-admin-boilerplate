# GitHub Actions Workflows

CI workflow definitions. They divide into gates that stop Pull Requests, the supply-chain cooldown, scans for secrets and misconfiguration,
and gates that act at the release promotion boundary.

The tool assignment is owned by [ADR-0501](../../docs/adr/0501-development-tooling-composition.md) decision 4,
and the check definitions by `.makefiles/`. This directory owns **only the trigger conditions and the constraints specific to GitHub Actions**.

## Trigger policy

| Group | When it runs | What it does |
| --- | --- | --- |
| Pull Request gate | Pull Requests targeting a line | Each check's workflow starts itself on that Pull Request, and `pr-gate.yaml` waits for the runs of the checks that must run and stops the merge on lint / tests / drift between declaration and reality |
| Line verification | Push to a line | The workflow of each required check determined by the tree alone (for checks started as a group, the grouping workflow) starts on that push without path filtering, and `line-verify.yaml` waits for their runs. Promotion to a deploy branch waits for its success |
| Scheduled verification | Daily (and manual dispatch) | `scheduled-verify.yaml` runs the same checks as line verification, against the tip of the default branch on schedule and against the chosen ref on manual dispatch (the scheduled-run row of ADR-0401 decision 8). It stops nothing and notifies the maintenance channel of failures |
| Path to deploy branches | Pull Requests targeting a deploy branch | The per-target `deploy-gate-<env>.yaml` reports the source of the commit entering the deploy branch and the plan of the target env. `deploy-gate.yaml` holds the check common to all targets (`call-trivy-release-gate`) |
| Supply-chain cooldown | Pull Request (judged by the gate) and weekly | Stops adoption of just-published versions with a window and collects expired bypasses |
| Scanning | Pull Request (judged by the gate) and weekly (`<x>-schedule.yaml`) | Reports secrets, misconfiguration, dependency vulnerabilities, and holes in the workflows themselves |
| Image scanning | Weekly and manual | `image-scan.yaml` builds the tool runner images (go_tools, node_tools, python_tools), checks OS packages and tools for known vulnerabilities with Trivy, and puts the findings in the job summary and an artifact. It stops nothing |
| Image scan upload | Same as above | The `upload` job of `image-scan.yaml` sends the findings to code scanning. The scan job has no write permission; only this job has `security-events: write` <!-- github-code-security:line --> |
| Repository hygiene | Pull Request (judged by the gate) | Stops the merge on spelling, on drift from the `.editorconfig` declaration, and on executable blobs added by any commit of the Pull Request, including one a later commit removed (`commitlint.yaml`) |
| Supply-chain hygiene report | Weekly and push to the default branch (one of the lines) | Puts OpenSSF Scorecard findings in an artifact. It stops nothing |
| Supply-chain hygiene report upload | Same as above | Sends OpenSSF Scorecard findings to code scanning <!-- github-code-security:line --> |
| Data-flow report | Weekly and manual | `codeql.yaml` analyzes `scripts/` (go) and the workflows (actions) with CodeQL and sends the findings to code scanning. The analysis jobs have no write permission; only the job that uploads SARIF has `security-events: write`. It stops nothing <!-- github-code-security:line --> |
| Agent configuration report | Weekly and manual | `agent-config-scan.yaml` scans the agent and skill definitions and MCP declarations under `.claude/` and `.codex/`, and puts the findings in the job summary and an artifact. It gives the tool no write permission. It fails when it cannot fetch the rules and the scan cannot stand. It stops nothing |
| Reader fuzzing | Weekly and manual | `go-fuzz-schedule.yaml` runs each Go fuzz target of the hand-written readers in `scripts/` for 60 seconds (on manual dispatch, the input number of seconds; it accepts only the form 1-999 seconds, and the total is capped at 25 minutes). Target enumeration and launch are owned by `scripts/lint/go-fuzz`, which fails when there are zero targets. It uploads failing inputs as an artifact and notifies the maintenance channel of failures. It stops nothing |
| Knowledge graph publication | Push to the release_base deploy branch and to each line, and manual | `graphify.yaml` uploads the knowledge graph of the Terraform configuration (AST only; it uses no LLM API and no key) and its provenance (`provenance.json`) as an artifact (`graphify-<run attempt>`, retained 90 days). A later push does not cancel a running publication; publications run one at a time per branch, and a waiting one is replaced by that of a later trigger on the branch (push, manual run or re-run). It stops nothing and calls no gate. The publishing step points graphify's output at a file on the runner and writes to the log only a one-line failure and, when the graph holds absolute paths of the machine, the field names, counts and first positions without the values. Fetching it locally is `make graphify-fetch`. The workflow of the published branch decides the form of the artifact, so after a change to that form a published branch without the change (a deploy branch before the promotion, or another line) cannot be fetched from until the change reaches it and is published (a manual run does not help, because it uses the workflow of that branch) |
| Upstream report | Weekly and manual | Writes to an issue versions newer than the declaration and drift between hand-copied lists and upstream. It stops nothing |
| apply | Push to a deploy branch that has an env | Applies the identity root and the workload root of that env's account, in this order. It notifies failures and prepares a revert branch that undoes the failure |
| Unlock | Dispatched manually by a human | Removes a state lock left beyond the apply job's timeout |
| Lock hold | Dispatched manually by a human | To exercise unlock before an incident, takes a state lock with the same role as apply and leaves it without releasing it |
| Drift detection | Daily and manual | Plans the identity root and the workload root of each env's account with the tree at the tip of the deploy branch, and records drift in an issue and a notification. It does not apply |
| ops-migrate | Dispatched manually by a human | Performs AWS writes outside the Terraform declaration once per mode — plan, apply, verify (and approve in envs with approvers) — and records them |
| Release promotion gate | Pull Requests targeting a deploy branch | Fails including vulnerabilities that have no fixed version |

Branch names are generated from [`branches.json`](../settings/branches.json) by `make repo-settings-apply`,
and `repo-settings-check` fails on drift. The apply trigger (`on.push.branches`) becomes the single deploy branch of the env
in the job's `environment:`. Other workflows put the marker `# branch-set: <set>` at the end of each generated line.

| Set | Expansion | Lines it may be placed on |
| --- | --- | --- |
| `ruleset` | Deploy branches and each line (`<prefix>**`). The same set the rulesets protect | `branches:` |
| `deploy` | Deploy branches | `branches:`, `if:` containing `contains(fromJSON('[...]'), <ref>)` |
| `lines` | Each line (`<prefix>**`) | `branches:`, `if:` containing `(startsWith(<ref>, '<prefix>') \|\| ...)` |
| `gate` | Each line (`<prefix>**`). The same as the target of the line ruleset (`lines`) | `branches:` |
| `deploy-env` | Deploy branches that have an env. The same as the union of the targets of their rulesets (`deploy-<branch>`) | `branches:` |
| `deploy-env:<env>` | The single deploy branch that applies env `<env>`. The same as the target of its ruleset (`deploy-<branch>`) | `branches:` |
| `release-base-lines` | The release_base deploy branch and each line (`<prefix>**`). The trigger of the workflow that publishes the knowledge graph. `scripts/toolchain/graphify-share` reads, from the same declaration, only the version-shaped lines among these as publication branches | `branches:` |

`repo-settings-check` fails on: unmarked `branches:` / `branches-ignore:` lists (except those of the apply workflow);
expressions that compare a value holding a branch name or ref (values under `github` and `inputs`, and values derived from them by functions or operators)
against a string built inside the expression (excluding terms generated on marker lines); and expressions it cannot parse. The discrimination rules are owned by the check ([`scripts/README.md`](../../scripts/README.md),
the `repo-settings/` row). Comparisons of values moved into `env:` or step / job outputs, and comparisons inside the shell, are not inspected.

## Pull Request gate

The checks of Pull Requests targeting a line (marker `# branch-set: gate`) are judged in one context by job `gate` of `pr-gate.yaml`
(ADR-0603 decisions 17 and 18). The line ruleset (`lines`) requires
only `gate`. Which checks run on which paths is owned by [`checks.json`](../settings/checks.json) (key semantics are in
"checks.json" of [`.github/settings/README.md`](../settings/README.md)). The judgment is owned by `scripts/release/ci-gate` (`poll`).

- **Only the declaration holds the conditions for running.** Each check's workflow, other than those a grouping workflow starts (next item), starts itself on `pull_request`. Its `types`, `branches`, and `paths`
  (between `# check-triggers:begin` and `# check-triggers:end`), the title of its runs (`run-name`, between `# check-triggers-title:begin` and
  `# check-triggers-title:end`), and its top-level `concurrency` (between `# check-triggers-concurrency:begin` and
  `# check-triggers-concurrency:end`) are written from `checks.json` and `branches.json` by `make check-triggers-apply`, and `make check-triggers-check`
  fails on drift (the `check-triggers/` and `lib/checktriggers/` rows of [`scripts/README.md`](../../scripts/README.md)). A check does not skip a job on its own condition
- **Checks that GitHub's triggers cannot select are started by a grouping workflow.** The checks whose `select` is `removal` are started together by
  `removal-gate.yaml`, and the plan checks (those with `plan_env`) by `plan-gate.yaml`.
  Job `select` (`make ci-changes`) judges with the same rules as the gate, and the per-check job `call-<name>` calls only the selected ones via `workflow_call`.
  `plan-gate.yaml` calls plan only after `detect-infra-code` succeeds ("Dependency on infra-code detection"). The gate receives those checks
  through the run of the grouping workflow. If `select` does not succeed, the calls are skipped and that run does not end in success
- **The declaration is read from the base commit and from the merge result.** The gate and job `select` read `checks.json` and `branches.json` from the tree of the Pull Request's
  base commit (the first parent of the merge commit `github.sha`) and from the tree of that merge commit, which the workflow definitions come from. A check that must run by either declaration
  must run, and a check that either counts toward pass/fail is counted. Changing one line of the declaration does not let a Pull Request skip its own check
- **Removing a check needs a mark that is already in base.** A check present in base and absent from the merge result fails the gate unless the base declaration has
  `removable` (the reason it may be removed) for that check. With the mark, the gate does not wait for the check and names it in a warning. To remove a check
  without the mark, first land a Pull Request that adds `removable`
- **Reverting the gate to a version that does not know `removable` takes two Pull Requests.** The gate runs the code of the merge result and reads base's `checks.json`, and it rejects unknown
  keys, so a single revert fails while base still has the key. First land a Pull Request that removes every `removable`, then revert the rest
- **The gate decides the checks that must run once and queries their runs.** Job `gate` (`make ci-gate-poll`) decides, once at start, the checks that must run with the same
  rules as `make ci-changes`, and then every 20 seconds queries the `pull_request` workflow runs for the Pull Request's head SHA. It judges by the conclusion
  of the newest run (its latest attempt) per workflow file. It reads no commit statuses or check runs. The job's `permissions` are only `actions: read`, `contents: read`,
  and `pull-requests: read`
- **The gate tells its own runs by their title.** The generated `run-name` titles a run on a Pull Request `pr=<number> base=<branch> action=<action>`. The gate counts only the
  runs whose title shows the number and the current base of its own Pull Request, and treats any other run as not yet created. Runs of a Pull Request with the same head into another base,
  and runs from before a retarget, are therefore not read
- **The gate does not decide in its first 2 minutes, and checks again right before passing.** Until 2 minutes after its start it does not decide from the conclusions of runs, so that a run
  listed late is seen. Right before passing it reads the Pull Request, and fails when the head or the base has changed since it started
- **The gate passes only when every check that must run succeeds.** Among the checks counted toward pass/fail, those that must run must be `success`, and declared checks that must not run
  pass when they have no run, and otherwise must be `success`. The presence of the required fields is checked for every run read, before narrowing. It fails when the newest run of a check that must run is not created within 5 minutes, when the verdict is not settled within
  60 minutes (the job's `timeout-minutes` is longer than that; both are counted from the start of the judgment program, a little after the job starts), when the set of checks that must run cannot be determined, and when no check counts toward pass/fail. Checks whose `required` is `false`
  appear in the judgment table but do not count toward pass/fail. The table lists every entry in the job summary,
  with links to the runs, and, for counted checks only, the failed jobs and steps and the next step when a check failed or was not created
- **Rerun the gate after rerunning a failed check.** A rerun of a check does not start the gate. Once the check has succeeded, rerun the gate. Its 5 and 60 minutes are counted anew
- **A check with parts selects steps within its job.** A check whose `checks.json` entry has `parts` (`repo-lint`)
  has one or more steps per part within one job. Its leading job `select` (`make ci-changes`) adds the parts to run to its output as the literal `<check>:<part>`.
  Each part step's `if:` ends with
  `(needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), '<check>:<part>'))` and runs everything when the output is empty —
  `select` judges only on Pull Requests and not on the removed tree, so line verification, scheduled verification, and the removed tree run every part.
  The judgment step counts as success only steps skipped because they were not selected, and fails when no step of a selected part exists. The gate
  reads only the conclusion of that run. The shape is checked by `make required-check-lint` and `make actions-cutoff-lint`
- **A new head cancels the gate of the earlier head.** The `concurrency` of `pr-gate.yaml` is a fixed group with `cancel-in-progress: true`, and the gate of the new head
  reports. If the gate's run cannot start, `gate` is not reported and the merge stops (ADR-0603 decision 18)
- **After changing the base, push or reopen the Pull Request.** The checks do not trigger on `edited`, so a changed base does not start them, and the gate, which counts only runs for the
  current base, fails unless the same head already has them. A push or closing and reopening the Pull Request starts them. Editing only the title or the body reruns only the gate
- **Only the gate triggers on `edited`.** The judgment depends on base, so it reruns when base is changed. Skipping title-only edits with a job `if:` would make `gate` skipped (counted as success) and could overwrite a failed `gate`, so it does not skip. Multiple `gate` checks on the same SHA are accepted (ADR-0603's non-guarantees)

### Line verification

On each push to a line, the workflow of every check in `checks.json` whose `scope` is `tree`, whose `required` is `true`, and that has no
`plan_env` starts itself against that commit's tree without path filtering (checks a grouping workflow starts run from
that grouping workflow). `line-verify.yaml` (marker `# branch-set: lines`) queries the `push` runs for that commit and that line created from 1 minute before its own run onward (the newest run per workflow file), and its only job
`line-gate` (`make ci-line-poll`) reports in one context (ADR-0603 decisions 37 and 38). The declaration is read from the tree of the pushed
commit.

- It passes only when the run of every one of those checks is `success`. It fails on events other than push and on refs that are not lines
- When a later push arrives at the same line, the earlier push's runs of each check and of `line-verify.yaml` are cancelled
- The deploy branch ruleset (`deploy-<branch>`) requires `line-gate` and does not require
  `gate`. The head of a promotion Pull Request is the tip commit of the line, and it waits for the `line-gate` of that push. A commit that did not become
  the tip of the line and a commit whose run was cancelled do not have a successful line verification from a push to the line and do not enter a deploy branch.
  Required checks are matched only by name and reporting app, so `deploy-source-check-<env>` verifies by run, not by name
  ("Path to deploy branches")
- It does not wait for plan. Plan depends on AWS state, is not determined by the tree alone, and runs only on Pull Requests ("Plan job")
- `line-verify.yaml` triggers only on push and does not filter pushes by path. The job id `line-gate` is not placed outside this
  workflow — a skipped job's check satisfies a required context of the same name on the same commit as success

`scheduled-verify.yaml` calls the same checks as those whose runs `line-verify.yaml` waits for, against the tip of the default branch on the daily schedule and against the chosen ref on manual dispatch
(the scheduled-run row of ADR-0401 decision 8). The purpose is to learn, even on days when the line does not move, that a check broke because of a change outside the tree such as a runner image update,
before the next Pull Request is blocked by it. It has no judgment job (`line-gate`). This keeps the scheduled run's
check-runs out of the `line-gate` context that promotion waits for. `make required-check-lint` confirms that it has a schedule,
does not trigger on push or pull_request, calls the same set of checks as line verification without conditions (`if:`, `needs:`),
and that the failure notification job waits for every check.

- `secret-scan.yaml` scans the entire history on the schedule trigger. Detections in the daily run reach the maintenance channel as failures.
  Only failures of the weekly `secret-scan-schedule.yaml` reach the security channel

### Path to deploy branches

The per-target `deploy-gate-<env>.yaml` (marker `# branch-set: deploy-env:<env>`) triggers on Pull Requests targeting the deploy branch of env `<env>`,
and reports with native jobs the target-dependent contexts (the source check and the
plan judgment) that its ruleset (`deploy-<branch>`) directly requires. `deploy-gate.yaml` (marker `# branch-set: deploy-env`) reports what is common
to all targets.
The context of a job inside a reusable workflow is prefixed with the caller's name and does not match the required name. A promotion
Pull Request does not rerun the code checks; it waits for line verification's `line-gate` ("Line verification").

| workflow | job | What it reports |
| --- | --- | --- |
| `deploy-gate-<env>.yaml` | `deploy-source-check-<env>` | The source of the commit entering that target (ADR-0603 decision 31; the judgment's content is in "Apply job"). The egress permission admission in the same job (ADR-0603 decision 46) opens the target's tip tree and the head tree as data and does not execute their code |
| `deploy-gate-admin.yaml` | `plan-admin-identity`, `plan-admin-workload` | The plan judgment of env `admin` ("Plan job") |
| `deploy-gate-<env>.yaml` (`<env>` is `security`, `log-archive`, `dev`, `stg`, `prd`) | `plan-<env>-identity`, `plan-<env>-workload` | The plan judgment of member-account envs ("Plan job") |

- **Target-dependent checks are placed in per-target workflows and trigger only on Pull Requests targeting that target.** Promotion carries the tip
  commit of one line to all targets side by side, so the promotion Pull Requests share the same head commit. Checks attach to commits, so
  if target-dependent judgments (tree match of the source check, that env's plan) were reported under the same name for all targets, another target's success or skip
  would be indistinguishable from this target's failure and could satisfy the required check (the same reason as ADR-0603 decision 38). Skipping by looking at the target in a job `if:`
  is not adopted either. A workflow for a different target does not trigger, so no check of that name attaches. That the triggers match exactly the targets that require them
  is checked by `make required-check-lint`; that a `pull_request` workflow holding a plan job is the `deploy-gate-<env>.yaml` of the credentials' env
  with the marker `deploy-env:<env>` is checked by `make oidc-job-lint`

- The source check job checks out the Pull Request's base commit (`ref: github.event.pull_request.base.sha`,
  `fetch-depth: 0`) and judges with the declaration and `scripts/repo/repo-settings` found there. A Pull Request cannot rewrite the check's code or
  the declaration. The egress permission admission (`make promotion-egress-gate`) also runs with the base commit's code; the head tree is extracted from local git
  objects and only read as data, and that tree's Makefile, Go, and Terraform are not executed.
  The job definition itself is the Pull Request side's and can be rewritten. `deploy-gate-<env>.yaml` and
  `scripts/repo/repo-settings/` are placed under code owners (ADR-0603's non-guarantees)
- The judgment depends on base, so `deploy-gate-<env>.yaml` also triggers on `pull_request` `edited` (including base changes).
  For a Pull Request whose base was changed to a deploy branch with an env, the source check and plan for the new base's target run. That `types`
  includes `opened`, `synchronize`, `reopened`, `edited` is checked by `make required-check-lint`
- **Admission code and the shape of the declarations it reads do not go in the same change.** Promotion admission reads the head tree with the target tip's code, so
  if a shape the admission code does not know (a kind of `ci.mk` entry point or a non-entry target, a field of the egress declaration, the names of workflow jobs, artifacts, or run-names,
  keys of the admission output, a make entry point called on the base commit) enters a line, promotions carrying that change stop at every target. First land only the admission code
  change and promote it to every deploy branch that has an env, then add the shape (ADR-0603 decision 52). Exclusions that the registry-to-entry-point correspondence
  tests need during that time are removed in the change that adds the shape. A line Pull Request with the order reversed is failed by `promotion-compat.yaml`, judged by the gate
  (ADR-0603 decision 50). This check builds the admission tool from `scripts` at the tip of each deploy branch (`refs/remotes/origin/<branch>`)
  and has it read the merge tree. The `scope` in `checks.json` is `pr`, so line verification does not wait for it (decision 51)
- `call-trivy-release-gate` calls `trivy-release-gate.yaml` unconditionally, because the trigger's `branches:` limits base
  to deploy branches

### Reporting of directly required contexts

A context that a ruleset directly requires **must be reported** before merge. GitHub does not read a check with no report
as "not applicable"; it keeps waiting — the Pull Request never becomes mergeable. Therefore the `pull_request` of the workflow that reports that context
has no `paths:`, and `branches:` is limited to a list generated from `branches.json` with the marker `# branch-set: <set>`
(ADR-0603 decision 16). `line-gate` reports on push.

`make required-check-lint` takes the `rulesets/` declarations, `checks.json`, and `branches.json` as input and checks the following (ADR-0603 decisions 19 and 20; the full rules
are in the `required-check-lint/` row of [`scripts/README.md`](../../scripts/README.md)).

- Exactly one job reports each directly required context; it does not call a reusable workflow and has no `name:`;
  its workflow has no `workflow_call`; and `pull_request` has the shape above. If `branches:` is placed, its marker's
  set is the same as the target of the ruleset that requires the context (`gate` for `lines`; `deploy-env` if every `deploy-<branch>` requires it;
  `deploy-env:<that env>` if only one `deploy-<branch>` does). The workflow of a context required by a `deploy-<branch>` ruleset has, in `pull_request` `types`,
  `opened`, `synchronize`, `reopened`, `edited`
- The line ruleset's required checks are exactly the one `gate`
- Between the check-triggers markers of the workflows of checks that start themselves and of `removal-gate.yaml` and `plan-gate.yaml` (the triggers, the run title, and the workflow's
  `concurrency`), the text is the same as what `make check-triggers-apply` writes from the declaration. No other workflow has the markers, no two checks share one workflow,
  no check uses the name of a grouping workflow, and no workflow absent from the declaration starts on a Pull Request to a line
- `pr-gate.yaml` triggers only on `pull_request`, its `concurrency` is only the fixed group and `cancel-in-progress: true`, and it has only job `gate`.
  That job has only `runs-on`, `timeout-minutes` (longer than the 60-minute polling limit), `permissions` (only `actions: read`, `contents: read`, and `pull-requests: read`), and `steps`,
  and its steps, besides the egress-generated triple, are exactly a checkout without `ref`, setup-go, fetching the Go modules, and `make ci-gate-poll`
- `line-verify.yaml` triggers only on `push`, that push includes every line without path filtering, and it has only job `line-gate`. The job has the same shape as `gate`,
  with its own fixed group, `permissions` of only `actions: read` and `contents: read`, a checkout that does not fetch the history, and `make ci-line-poll`
- `removal-gate.yaml` and `plan-gate.yaml` call each of their checks exactly once as `call-<name>`, with fixed `needs`, `if:`, and `uses:` and with the
  `permissions` and `secrets` built from the called workflow's declaration, and their only other job is `select` (`plan-gate.yaml` also has `detect-infra-code`).
  The gate reads only the conclusion of the grouped run, so a call skipped on a condition that differs from the declaration would turn green without the check running.
  The `call-<name>` of a plan check has `needs: [select, detect-infra-code]` and an `if:` with `needs.detect-infra-code.result == 'success'` as one term of the conjunction
  ("Dependency on infra-code detection")
- `select` (which the workflow of a check with parts also has) has the fixed shape that passes the output of `make ci-changes` through unchanged; the `if:` of each part's step
  ends with the selection expression that reads that output; and the job holding that step has `select` directly in `needs`
- The content between the check-callers markers of `scheduled-verify.yaml` (the `call-<name>` jobs and
  the sequence of calls in the `needs` of `notify-failure`) is the same as what `make check-callers-apply` writes from the declaration,
  and there is no `call-<name>` outside the markers
- A `call-<name>` job between the markers has no `with:`, has in `permissions` the union of the permissions of the called jobs, and in `secrets:`
  passes `${{ secrets.<name> }}` to the names of the callee's `workflow_call.secrets`.
  It has neither `needs` nor `if:`. This shape is owned by `lib/checkcallers` and is not written by hand
- The workflows named by `checks.json` have the shape in "Check workflows" below
- The job ids `gate` and `line-gate` do not appear outside their respective workflows, and
  no `call-<name>` id has the same name as a required context
- The judgment job reporting a plan context `plan-<env>-<root>` (the `contexts` of checks in `checks.json` that have `plan_env`) has in `needs` only
  the plan body job in the same workflow that runs `make ci-plan-<env>-<root>`, its `if:` is `always()`, and it judges
  with `make ci-needs-judge` only. It also fails when the same workflow does not have exactly
  one body ("Plan job"). Conversely, it fails when a plan body in a workflow triggered by `pull_request` does not have
  the declared context
- The workflow of a context required only by a single-target ruleset triggers only on `pull_request` and has a `branches:` marker
- The job reporting the source check context has no `needs`, `if:`, or `continue-on-error`; before the judgment step it checks out the base
  commit exactly once unconditionally; it has exactly one unconditional step consisting only of `make deploy-source-check RUNNER_MODE=host`;
  and that step's `env` is only the Pull Request's `BASE_REF`, `BASE_SHA`, `HEAD_SHA`, `DEFAULT_BRANCH`

### Check workflows

The workflows named by `checks.json`, except those a grouping workflow starts, start themselves on `pull_request` and, if line verification waits for them, on a push to a line. They are also called via `workflow_call` from `scheduled-verify.yaml` and `<x>-schedule.yaml`,
and the checks a grouping workflow starts are called from `removal-gate.yaml` or `plan-gate.yaml`. Whether to run is decided by the trigger generated from the declaration or by the caller;
the workflow does not skip on its own conditions (ADR-0603 decisions 16, 17, and 19).

- **Their `pull_request` trigger, and their `push` trigger if line verification waits for them, are only the generated ones.** The workflow of a check that starts itself places these only between the check-triggers markers ("Pull Request gate").
  The checks a grouping workflow starts trigger on neither.
  A `schedule` trigger, and the `push` trigger of a check line verification does not wait for (code scanning after a merge to a protected branch, etc.), may be held by the workflow itself
- **A job `if:` may be placed only when its value is exactly `always()`,** except in the job `comment` below. If a check's workflow skips a job on its own condition,
  the run ends in success without checking. `always()` is a condition on the side that runs the job and creates no skip
  - `report` of `sonarcloud.yaml` has this. It writes scan failures to the Pull Request too, and the event is looked at in the `if:` of the step that writes to the Pull Request <!-- sonarcloud:line -->
- **A step of a required check does not skip the check by its own condition.** A skipped step does not fail the job, so the run ends in success without checking.
  `continue-on-error` is placed only on a step that sends SARIF. The permitted terms, and what is not
  inspected (such as conditions inside the shell of `run:`), are owned by the `required-check-lint/` row of [scripts/README.md](../../scripts/README.md)
- **In a required check, only the job `comment` writes to the Pull Request.** The jobs that run the check execute code fetched from outside, so their token has no `pull-requests: write`. The check job hands over
  the status and the title as job outputs and the body as an artifact, and `comment` waits for every other job, downloads the body, and calls `upsert-pr-comment`. It inspects nothing, so it is the one job that skips
  on its own condition (it runs only on a Pull Request) and the one job with `continue-on-error` (ADR-0603 decision 17). `make required-check-lint` holds it to that shape; a job of that name with any other step is an ordinary check job.
  A workflow that calls the check still grants `pull-requests: write`, because GitHub does not let a called job exceed its caller; the check jobs do not receive it.
  If the download itself fails, the comment reads as cut off although the check finished; the verdict of the check is unchanged.
  On a Pull Request from a fork the token is read-only, so no comment appears and the verdict is unchanged
- **Only the generated top-level `concurrency` is placed.** The `concurrency` of a workflow that starts itself is generated with its triggers, so that a later start cancels the previous run.
  The group is separated by ref for Pull Requests and pushes and by run for other events, and, for the checks the same run calls again on the removed tree, also by input `remove_samples`.
  The group of a called workflow is evaluated with the caller's `github`. Jobs have no `concurrency`, and a workflow that triggers only on `workflow_call` has no top-level `concurrency` either;
  cancellation of its run is handled by the caller's group
- **They are called on the removed tree too.** A workflow called by `removed-tree-verify.yaml` with input `remove_samples: true` has, immediately after every checkout, a step that applies the removal diff; that pass does not write results to the Pull Request and separates artifact names by input. The checks called and the exclusions are owned by `scripts/lib/removedtree`, and the shape is checked by `required-check-lint` (the `lib/removedtree/` row of [scripts/README.md](../../scripts/README.md)) <!-- remover:line -->
- **Code scanning on the default branch is updated by the runs on pushes to the lines.** The default branch is one of the lines. A workflow that sends SARIF
  to code scanning includes the lines in its own `push` without path filtering; being called by another workflow does not count. A failed upload is tolerated
  only on a Pull Request (`continue-on-error: ${{ github.event_name == 'pull_request' }}`): an outage of code scanning does not block a merge, and on other triggers the run fails so that
  stale findings on the default branch are visible. While the outage lasts, line verification stays red and promotion waits. If line verification
  waits for the check, the `if:` of the sending step and of the job holding it (including those of the steps leading to the upload inside the sending
  composite action) is written only with fixed terms that hold no condition on the event or the ref (success of runner preparation, `always()`) —— not the
  existence of the SARIF file, whose absence must fail the upload —— and the sending job's effective permissions (the workflow's if the job has none) have `security-events: write`. Such a check does not call a reusable workflow of this repository that sends SARIF, and is not started as a group. However, a workflow whose triggers
  <!-- github-code-security:replace-begin -->
  include `schedule` and otherwise only `workflow_dispatch` (such as the weekly scan `codeql.yaml`) updates code scanning on the default branch once a week
  by design, so it is outside this rule. Whether the `if:` of a workflow whose result line verification does not wait for
  (`scorecard.yaml`) reaches the sending step on a push to the default branch, and uploads inside actions and reusable workflows outside the repository, are
  <!-- github-code-security:replace-with -->
  <!-- = include `schedule` and otherwise only `workflow_dispatch` updates code scanning on the default branch once a week -->
  <!-- = by design, so it is outside this rule. Whether the `if:` of a workflow whose result line verification does not wait for -->
  <!-- = reaches the sending step on a push to the default branch, and uploads inside actions and reusable workflows outside the repository, are -->
  <!-- github-code-security:replace-end -->
  not checked

The shape is checked by `make required-check-lint`.

## Jobs that run Terraform

### Dependency on infra-code detection

A job that runs `terraform` with AWS credentials depends on the success of infra-code detection
(ADR-0601 decision 9, ADR-0103). `needs:` cannot cross workflows, so a job that runs `make infra-code-gate` is placed inside the workflow
holding that job, and the job depends on it via `needs:`. The exception is a job in a workflow that triggers only on `workflow_call`.
A called workflow does not start until the caller's job starts, so it suffices that the caller's job has in `needs:` the
detection job in the caller's workflow and, if it has an `if:`, places `needs.<detection-id>.result == 'success'` as one term of its top-level conjunction (`&&`).
It is a violation if there is no caller or if even one caller does not wait for detection. `detect-infra-code` in `plan-gate.yaml`
is this detection for calls to the plan workflows (`terraform-plan*.yaml`). If a job has an `if:`, it
includes `needs.<id>.result == 'success'` and places no status functions (`always()`, `!cancelled()`, etc.), disjunction, or negation
— placing them lets the job with credentials run even when detection fails. Jobs in check workflows have no `if:` and wait on the
implicit success condition of `needs`. The detection job is not path-filtered within its workflow, because the inputs that change its judgment
(declarations, Rego, ADRs, the code owner declaration) are broad. Detection inside a check workflow runs when that workflow runs.
`infra-code-gate.yaml` starts on Pull Requests matching the `paths` of check `infra-code-gate` in `checks.json`,
and that those `paths` cover every input the detection reads is confirmed by `make infra-code-gate` (`infra-code-gate decl`).

### Plan job

The plan job assumes the plan role via OIDC under environment `admin-plan` (ADR-0602 decision 14) and plans the management account's
identity root and workload root. There are two placements.

| job | Trigger | Judgment |
| --- | --- | --- |
| `plan-admin` of `terraform-plan.yaml` (plans the identity root and the workload root, in this order, in one job) | Called by `plan-gate.yaml` as `call-terraform-plan-admin` (`terraform-plan-admin` in `checks.json`). Its `plan_env` is `admin`, so it runs only on Pull Requests whose base is a `from` line of `admin` and whose changed files match `paths` | Counts toward the gate's pass/fail |
| `run-plan-admin-identity`, `run-plan-admin-workload` of `deploy-gate-admin.yaml` | Pull Requests targeting deploy branch `admin`. Not path-filtered — state on the AWS side changes the plan regardless of which files changed | The judgment jobs `plan-admin-identity`, `plan-admin-workload` in the same workflow are directly required by the `deploy-admin` ruleset (the `contexts` of `terraform-plan-admin` in `checks.json`) |
| `plan-<env>` of `terraform-plan-<env>.yaml` (`<env>` is `security`, `log-archive`, `dev`, `stg`, `prd`; plans the identity root and the workload root, in this order, in one job) | Called by `plan-gate.yaml` as `call-terraform-plan-<env>` (`terraform-plan-<env>` in `checks.json`). Its `plan_env` is `<env>`, so it runs only on Pull Requests whose base is a `from` line of `<env>` and whose changed files match `paths` | Counts toward the gate's pass/fail |
| `run-plan-<env>-identity`, `run-plan-<env>-workload` of `deploy-gate-<env>.yaml` | Pull Requests targeting the deploy branch of env `<env>` (same reason as admin) | The judgment jobs `plan-<env>-identity`, `plan-<env>-workload` in the same workflow are directly required by the `deploy-<env>` ruleset (the `contexts` of `terraform-plan-<env>` in `checks.json`) |

Line verification does not wait for plan ("Line verification").

- **The required plan context for a deploy branch is reported by the judgment job.** `deploy-gate-<env>.yaml` has the detection job
  `detect-infra-code`, the plan body `run-plan-<env>-<root>` that waits for its success, and the judgment job
  `plan-<env>-<root>` that has only the body in `needs` (`if: ${{ always() }}`, `make ci-needs-judge`). If the body were directly required, a body
  skipped because the detection job failed would count as success, and a Pull Request whose detection failed could be merged. The judgment job treats the body's
  `failure`, `cancelled`, and `skipped` all as failing. The judgment job
  checks out the Pull Request's base commit and runs `make ci-needs-judge`. The plan rows are in the body job's log and
  not in the judgment job's log (the `CHECK` of `make pr-plan` is the body job's name). The shape is checked by `make required-check-lint`

- **The identity root plan also judges the order of closing bootstrap (ADR-0604 decision 6).** Stage `ci-bootstrap-close` reads
  the `removed` blocks of the management account's identity root in the checked-out tree. A member plan, if there is a `removed` block releasing that env,
  is required to have no changes and to hold the resources of the imported module. The management account's plan requires that the member plans of the
  released envs be counted by the gate. Whether a Pull Request closing bootstrap can be merged into the release line is decided by
  `call-terraform-plan-<env>` in the same `plan-gate.yaml` run

- **The full plan text is not written to public logs.** The full text goes to the plan output Bucket, and the log and job summary
  show only the exit code, counts, object key, SHA-256, version ID, and, among values derived from the full text, those matching the permitted grammar
  (`scripts/lib/publicdiag`) (ADR-0602 decision 13, `.makefiles/terraform/operation/ci.mk`).
  These are failure diagnostics (AWS service, operation, error code, denied Action, file and line of a condition failure), addresses of changing
  resources, and rule IDs and counts of Policy violations; the violation messages go to the full text. The full text holds, in order,
  the `-json` streams of init, plan, and apply, and the human-readable plan diff (`terraform show`). The evaluation of the CI role's policy
  documents in the identity root plan (`plan-permissions` of `scripts/aws/bootstrap-check`) also shows only per-area counts and a summary of rows that differ from expectation; for aws
  failures it shows only fields matching the permitted grammar, and the aws error messages go to the full text
- **Failure diagnostics are read from the diagnostic rows in the log and job summary.** For failures whose cause is only in the AWS message, read the full text; for denials and
  permission propagation delays, read `make ci-trail` (CloudTrail) (the means per category are in the table in `docs/setup/bootstrap.md`). `make ci-trail` is
  a human's local entry point, and its principal is an IAM Identity Center permission set that only reads CloudTrail. Until the permission set is
  wired, run it with an IAM user that only reads CloudTrail, and do not run it with root credentials
  ("Pulling denials from CloudTrail" in `docs/setup/bootstrap.md`)
- **The full text is read by the version ID in the log, and its SHA-256 is verified.** The plan role can write to any key under `pr/*` and `branch/*`,
  so the latest version read without specifying a version may have been written by another run (ADR-0602's non-guarantees).
  After `aws s3api get-object --bucket <Bucket> --key <key> --version-id <version-id> plan.txt`,
  confirm that `openssl dgst -sha256 -binary plan.txt | base64` matches the sha256 in the log. The full text is encrypted with the state key,
  and the reading principal needs decryption under the Key Policy. The Key Policy allows decryption only to the CI role, so
  no principal exists through which a human can perform this procedure (unsupported in `usecases/state-backend/README.md`)
- **The AWS account ID is placed in secret `AWS_ACCOUNT_ID` of environment `admin-plan`.** The declaration
  (`environments.json`) holds no secrets, so an administrator places it. Without it, the refusal step fails
- **Pull Requests from forks and Dependabot fail in a step before credentials are obtained.** They are not skipped
  (ADR-0602 decision 14). Pull Requests from the Copilot coding agent run only when a human approves the workflow run.
  Do not enable repository settings that skip this approval (no check reconciles the setting)
- **After assuming the plan role and before planning, it confirms that assuming the apply-family roles is denied.**
  `make ci-assume-denied` uses the same job's OIDC token to assume every other role of the kinds triggered by `pull_request`
  (`DeniedRoles` in `scripts/lib/cientry` derives them from the registry), and
  fails unless all of them are STS `AccessDenied`. It also checks the three ops-migrate roles (ops-plan, ops-apply, ops-verify).
  While identity roots outside log-archive are declared at stage 1 (`ops_ledger_key_lookup = false`; deployment-identity/ADR-0201 decision 24),
  an account without the role can exist, so `AssumeDeniedFrom` in the registry excludes it from this check (consistency with the stage is
  checked by the tests of `lib/cientry`). It holds no credentials. This step of the plan job cannot be skipped, and
  if it is missing, `make oidc-job-lint` fails. Failed assumes are recorded in CloudTrail per run (session names start with `gha-denied-`)
- **A plan targeting the release line is a diff against the management account's current state.** What is applied to the management account is
  the tree of deploy branch `admin`, so changes merged into the release line but not yet promoted to `admin` also appear in the diff
  (ADR-0603 decision 13). That diff can be larger than the change the release line Pull Request adds
- The job's shape (environment, role taken, trigger, refusal step, denial confirmation, terraform path, what may be placed in `run:` and `env:`) is
  checked by `make oidc-job-lint`. The body of the refusal step is shell and cannot be selected by its text; code owner review owns it
- **A workflow holding a plan job triggers only on `workflow_call`, or only on `pull_request` of `deploy-gate-<env>.yaml`.**
  The `<env>` of `deploy-gate-<env>.yaml` is the env of the plan job's credentials, and the `branches:` marker of `pull_request` is
  `# branch-set: deploy-env:<env>` (`make oidc-job-lint`).
  A job that calls a reusable workflow while passing `id-token: write` (`call-terraform-plan-admin`) calls a workflow under this repository's
  `./.github/workflows/` that triggers only on `workflow_call`, and limits permissions to `contents: read` and
  `id-token: write`. The called job is itself subject to the plan job rules (`make oidc-job-lint`)

### Apply job

`apply-admin-identity` and `apply-admin-workload` of `terraform-apply.yaml` trigger on a push to deploy branch
`admin` of the management account (env `admin`), assume a role via OIDC (ADR-0602 decision 14), and apply the management account's roots.
`apply-admin-identity` takes the apply-identity role under environment `admin-apply-identity` and applies the identity root;
`apply-admin-workload` takes the apply role under environment `admin-apply` and applies the workload root. They are not path-filtered.
Member-account roots are applied in the same shape by `apply-<env>-identity` and `apply-<env>-workload` of the per-env `terraform-apply-<env>.yaml`,
on a push to the env's deploy branch, under environments `<env>-apply-identity` and `<env>-apply` respectively
(`<env>` is `security`, `log-archive`, `dev`, `stg`, `prd`). Deploy branch names are
mapped to envs by `branches.json` (`security` and `log-archive` are the same as the env; `dev`, `stg`, `prd` are `develop`, `staging`, `production`).
`on.push.branches` is generated from `branches.json` by `make repo-settings-apply`, and `make repo-settings-check`
fails on drift ("branches.json" in [`.github/settings/README.md`](../settings/README.md)).

- **Only `admin` applies to the management account** (ADR-0601 decision 4). The release line (`release/*`) and
  the hotfix line (`hotfix/*`) are lines that collect changes, and their pushes do not trigger apply. If multiple
  branches apply to one state, a push from a lagging branch re-applies an old configuration. The deployment branch policy of environments `admin-apply-identity`
  and `admin-apply` allows only `admin`
- **Changes are applied by promotion.** A change is first merged into the release line, and merging the Pull Request from that release line to `admin`
  runs apply. On Pull Requests targeting `admin`, the source check and plan of `deploy-gate-admin.yaml` run. `admin` advances only by
  Pull Request merges (ruleset)
- **Which commits may enter `admin` is determined by reachability, not by branch name.** `deploy-source-check-admin` (`deploy-gate-admin.yaml`), required by the `deploy-admin` ruleset,
  passes only Pull Requests that satisfy all of the following (ADR-0603 decision 31). It does not look at the head branch name — a branch matching a protection pattern
  can be created with write permission, but only administrators can change the default branch
  - The default branch is one of the `from` lines of `admin` (`release/`) and is not a deploy branch itself
  - The head commit is an ancestor of `origin/<default-branch>`
  - `git merge-tree --write-tree <base> <head>` does not conflict, and its tree matches the head tree

  As a result, the `admin` tree always matches the tree of a commit reviewed on the release line. Feature branches and
  the hotfix line cannot enter `admin`
- **Promotions to `admin` are admitted one at a time (ADR-0603 decisions 40-42).** After the source check, the same job judges admission with `make promotion-lock-gate`.
  It passes only when the trigger's base is the current tip of `admin`, the latest attempt of the apply for that tip succeeded for both identity and workload
  (or the owner approved recovery), and the Pull Request is the only open Pull Request targeting `admin`. The evaluated tuple is kept in the job's
  outputs and an artifact (`promotion-lock-<attempt>`), and the plan job starts after this job succeeds. A merge into `admin`
  is performed only when `make promotion-lock-merge-check PR=<number> HEAD=<SHA>`, run just before the merge, returns 0
- **Promotion to `production` is admitted after the preceding apply succeeds (ADR-0603 decisions 43-45).** After the source check, `deploy-source-check-prd`
  judges admission with `make promotion-order-gate`. It passes only when the tip of one of the predecessors named by `after` in `branches.json` (`develop`,
  `staging`) is a merge commit with the same tree that has this head as its second parent, and in the latest
  attempt of the apply for the push to that tip, the identity and workload applies succeeded. It does not add required contexts. The merge is performed only when
  `make promotion-order-check PR=<number> HEAD=<SHA>`, run just before the merge, ends with the line `promotion-order: verdict accept`
- **Promotion carries only commits whose line verification succeeded.** The `deploy-admin` ruleset requires `deploy-source-check-admin`, plan, and
  `line-gate`,
  and does not require `gate`. A promotion Pull Request does not rerun the code checks;
  it waits for the head commit's `line-gate` ("Line verification") (ADR-0601 decision 10)
- **The success of line verification is verified by run, not by name (ADR-0603 decisions 31 and 38).** Required checks are matched only by name and reporting app,
  and can be satisfied by a `pull_request` workflow in the head tree running a job of the same name. `deploy-source-check-<env>`,
  in addition to the three above, confirms that the head commit has a `line-verify.yaml` run triggered by a push to the default branch, that its latest
  attempt succeeded, and that job `line-gate` of that attempt succeeded, using the trigger event, branch,
  workflow file, and attempt and job conclusions that GitHub attaches to the run. After reading the job results it re-reads the run, and if the attempt, status, or conclusion
  changed (a rerun started), it does not count as success. A run missing record fields is an unreadable error even if other runs succeeded
- **Promotion merge procedure (ADR-0603 decision 31).** For every deploy branch, do the following in order. The job definition is the head tree's, so
  re-take the same verification locally and pin the merge to the verified head
  1. After `git fetch origin`, run `make promotion-source-check PR=<number> HEAD=<SHA>` and proceed only on 0. On success it
     prints the merge command last
  2. Merge only for the verified repository and head: `gh pr merge <number> --repo <owner/name> --merge --match-head-commit <SHA>`. If the head moved,
     GitHub rejects the merge
  3. After the merge, run `git fetch origin` and then `make promotion-reporter-check PR=<number> HEAD=<SHA>`. The expectations (target,
     required contexts, the workflow files that report them) are derived by reading, from git objects, the tree of the merge commit's first parent (the target's tip before the merge),
     not the working tree — the working tree may be the promoted, not-yet-trusted tree. If a workflow other than the expected one reported a
     check with a required name, it notifies and stops the next promotion
- **Every deploy branch has an env (ADR-0603 decision 36).** The source check is imposed by the rulesets of deploy branches that have an env,
  so `make repo-settings-check` fails on a deploy branch without an env
- **To stop, do not merge the Pull Request targeting `admin`.** Subsequent applies occur only on merges into `admin`
  (ADR-0601 decision 19). Do not move the default branch
- **Promotions are approved when opened and merged immediately when green.** This is the same for every deploy branch. When CI is green and the plan rows and
  the list of changing resources match the expectations in the body, merge immediately. Stopping before merge happens only in the cases of ADR-0601 decision 10.
  Merges into the release line are not stopped. Merging during the CI of a promotion Pull Request only advances the head and
  reruns that CI; no unverified tree enters (`deploy-source-check-<env>`, ADR-0603 decision 31). A merge into the release line
  does not reach the real environment until the next promotion, and an apply failure is fixed by a subsequent apply (ADR-0601 decision 19), so do not wait for the apply
  to finish either
- **During a hotfix, no deploy branch can be promoted to.** When `scripts/release/release` moves the default branch to `hotfix/*`,
  the default branch is not a `from` line, so `deploy-source-check-<env>` fails. After closing the hotfix, an administrator
  returns the default branch to the release line (`gh repo edit --default-branch release/vX.Y.Z`), merges the hotfix fix into the
  release line, and then promotes. Forgetting to return the default branch is caught by `deploy-source-check-<env>` at promotion time,
  but no check confirms that the fix was merged into the release line
- **A human cuts the tag after the `production` apply succeeds.** Success means both `apply-prd-identity` and `apply-prd-workload`
  of the `terraform-apply-prd.yaml` run succeeded. `make tag-*` does not confirm apply success
- **The Pull Request's plan is not carried over.** The job re-plans with the pushed commit, applies Policy to that plan
  (for the identity root, `plan.stateful_protection`, `plan.kms_key_policy`, `plan.resource_policy_exclusive`, `plan.s3_bucket_namespace`,
  `plan.state_backend_write_deny`, `plan.state_backend_bucket`; for the workload root, what `POLICY_NAMESPACES_<ENV>_WORKLOAD` in `ci.mk` lists per root. `plan.stateful_protection` and `plan.s3_bucket_namespace` apply to every root. Why other Policies do not apply to the actual plan of the workload root is in the
  non-guarantees of `usecases/ops-notification/README.md`), and applies only a plan that passed (ADR-0601 decision 6, ADR-0604 decision 11,
  `CI_APPLY` in `.makefiles/terraform/operation/ci.mk`). The plan takes the lock. A plan with no changes is also applied
- **Old commits are not applied.** A rerun uses the original run's commit and payload, so the job `if:` does not stop old
  runs. A step before credentials are obtained (`refuse-stale`) re-fetches the tip commit of the triggering branch with
  `git ls-remote`, and fails if it differs from the run's commit. It also fails if the tip cannot be determined uniquely. The lint
  (`make oidc-job-lint`) checks that the step's `run:` consists only of lines in this sequence and does not contain tools that call the REST API (`gh`,
  `curl`, `wget`, `api.github.com`) in its text — the REST limit is shared with PR CI.
  The shape of the sequence is owned by the `oidc-job-lint/` row of `scripts/README.md`. Which branches can trigger it is limited by the environment
- **One concurrency is placed for the whole workflow, and running applies are not stopped.** A waiting run is replaced by a run that arrives
  later, so commits in the middle of the line are not applied; only the latest commit is applied
- **terraform output is not written to public logs.** The log shows only the exit codes and counts of plan and apply, the key, SHA-256, and version ID of
  the object holding the full text, and diagnostic rows matching the permitted grammar; the job summary shows only counts, apply success or failure,
  the same key, SHA-256, version ID, and diagnostic rows (same as the plan job; the job summary is written on the failure path too). The full apply text is placed, for the identity root, under
  `apply/` in the same Bucket as the full plan text by the apply-identity role, and for the workload root, in the apply output Bucket by the apply role
  (ADR-0602 decision 13). After the Bucket name and key are obtained, a failure anywhere in plan, Policy, or apply
  places the full text before failing. apply is sent SIGINT after a time shorter than the job's `timeout-minutes`
  (`applyTimeout` of `scripts/aws/tf-local`), and if terraform stops on it, the full text is placed before failing.
  When stopped by job cancel or reaching `timeout-minutes`, and when writing to the storage fails, the full text cannot be placed
- **The AWS account ID is placed in secret `AWS_ACCOUNT_ID` of environments `admin-apply-identity` and `admin-apply`.**
  Without it, the refusal step fails. After placing it, rerun with "Re-run failed jobs" (it passes if the tip commit is unchanged)
- The detection job is placed in this workflow as `apply-infra-code-gate`. Naming it the same as
  `infra-code-gate` of `infra-code-gate.yaml` would make two jobs report a required context (`make required-check-lint`)
- **On the tree being applied, the resource creation order, the layer rules, and the root composition are checked.** `apply-resource-order-check` runs
  `make resource-order-check` ([`conftest/hcl/resource_order/`](../../conftest/hcl/resource_order/README.md)),
  `apply-layer-check` runs `make layer-check` ([`conftest/hcl/layer/`](../../conftest/hcl/layer/README.md)), and
  `apply-root-check` runs `make root-check` ([`conftest/hcl/root/`](../../conftest/hcl/root/README.md)),
  and the apply jobs wait for their success with `needs` and `if:`. On Pull Requests, `tf-lint` of `terraform-gates.yaml` (with `required` `true` in `checks.json`), judged by the gate,
  runs the same checks, and if that wiring comes off, `make oidc-job-lint` fails. However, required checks do not require base to be
  up to date, so the merged tree may not have been checked. The jobs a credential-taking job may place in `needs` are limited to the following (`make oidc-job-lint`). The `needs` of `revert-plan`
  holds no check jobs — revert is decided only by the apply job results, and an apply job whose checks failed ends as `skipped`
  - The detection job and these three check jobs. Each runs only the fixed make target, limited to a shape that can neither skip nor ignore failure
  - Only for the workload root's apply job, the identity root's apply job of the same env in the same workflow. The waiting side's `if:`
    includes its `result == 'success'`. The identity root's apply writes the apply role's permissions and permissions boundary,
    and the workload root's apply uses them, so they are applied in order within the same run
- **Per root, place one each of plan, apply, unlock, and lock-hold jobs.** Roots are limited to `env/<env>/identity/` (identity root) and
  `env/<env>/` (workload root) (ADR-0604 decision 5), and each needs one or more plan jobs triggered by Pull Requests and
  exactly one apply job, one unlock job, and one lock-hold job. A state reimport job (ADR-0602 decision 13)
  is placed at most once, only in roots that have a type to reimport. The make entry point is `ci-<kind>-<env>-<root>`
  (kind is a kind in the registry of `scripts/lib/cientry`; `<root>` is `identity` or `workload`). A change that adds a root adds those jobs in the same change.
  Placement and missing or extra jobs are failed by `make oidc-job-lint`, and the usecases a root calls and the backend configuration (key is the value of ADR-0604 decision 7, using a
  lock file) are failed by `make root-check`
- **Per env, exactly one each of the apply workflow, the unlock workflow, and the lock-hold workflow is placed.** If one workflow held applies for multiple envs,
  `on.push.branches` could not be fixed to one deploy branch (`make repo-settings-check`). The apply jobs of the same env's
  identity root and workload root are placed in the same workflow. The unlock jobs and the lock-hold jobs are likewise gathered into per-env
  workflows. State reimport jobs are placed in per-root workflows, and the job for the management account's identity root is placed in
  `terraform-reimport-admin-identity.yaml`. Workflow file names are not changed — `apply-revert` looks up the last successful run by workflow
  file name, so renaming cuts that history. The workflows of env `admin` keep names without an env (`terraform-apply.yaml`, etc.),
  and the workflows of other envs are named `terraform-{plan,apply,unlock,lock-hold,reimport}-<env>.yaml`
- **The full apply text of the workload root is placed in the apply output Bucket.** The full text of the identity root is placed under `apply/` of the plan output
  Bucket. The apply role cannot write to the plan output Bucket (chosen by `ci-prepare` of `scripts/aws/tf-local`)
- The job's shape (environment, role taken, trigger, dependency on detection, order check, and layer check, refusal step, terraform path, concurrency,
  what may be placed in `run:` and `env:`) is checked by
  `make oidc-job-lint`; that the apply entry point exits non-zero without calling apply on any of plan failure, mismatch between exit code and JSON, Policy violation, or missing evaluation
  is checked by the stage tests of `scripts/aws/tf-local`, which launch the stages in order with fake
  terraform, aws, and conftest

Not guaranteed:

- **That the Pull Request's plan and the apply's plan are the same.** Required checks do not require base to be up to date
  (`strict_required_status_checks_policy: false` in the ruleset declaration), so the merged tree
  can differ from the last planned tree. The apply job's plan and Policy are the last barrier
- **That a new release line can be promoted to `admin` as is.** A new line is cut from `production`. If `admin`
  has changes not in the new line (e.g. the new line was cut before the old line was released), the merge result tree does not match the head tree,
  and `deploy-source-check-admin` fails. Recovery is a Pull Request merging the old line into the new line (base merge), bringing
  the history of those changes into the new line. If those changes are not needed, revert them on the new line afterwards.
  Then promote
- **That the result of GitHub's merge matches the tree `deploy-source-check-admin` computed with `git merge-tree`.** Required checks
  do not require base to be up to date, so `admin` or the default branch may advance after the check. If they differ, the apply failure
  revert judgment detects it as a mismatch between the trees of `admin`'s tip and its second parent and does not prepare a revert. The reconciliation just before the merge
  (`make promotion-lock-merge-check`) looks only up to the admission tuple (the Pull Request's head, the tip of `admin`, the apply attempt), and
  does not look at the tip of the default branch or the tree of the completed merge. It also does not see merges that do not call the reconciliation (the GitHub UI, etc.) or interruptions between the reconciliation and the
  completion of the merge (ADR-0603 decision 40 and its guarantee scope)

### Unlock job

`unlock-admin-identity` and `unlock-admin-workload` of `terraform-unlock.yaml` are dispatched by a human via `workflow_dispatch`.
Locks of member-account roots are removed in the same shape by `unlock-<env>-identity` and `unlock-<env>-workload` of `terraform-unlock-<env>.yaml`,
under environments `<env>-unlock-identity` and `<env>-unlock` respectively. The branch to dispatch from is the env's deploy branch `<branch>` (`gh workflow run terraform-unlock-<env>.yaml --ref <branch>`).
`unlock-admin-identity` assumes the unlock-identity role under environment `admin-unlock-identity` and removes the lock file left in the state of the management account's
identity root (`identity/terraform.tfstate.tflock`). `unlock-admin-workload` assumes the unlock role under
environment `admin-unlock` and removes the workload root's lock file (`workload/terraform.tfstate.tflock`).
One dispatch looks at both roots and does nothing for a root with no lock. When an apply job stops on timeout, cancel, or
runner failure, the lock file remains and later applies fail to acquire the lock. Once the write denial
(ADR-0604 decision 9) is in place and the bootstrap temporary IAM user's exception is removed, the only IAM principals that can write to the state Bucket are the CI roles, so a human removes it with this job.

- **The unlock-identity and unlock roles can only remove the lock file of their respective roots.** All they hold is listing the state Bucket with the prefix limited to the lock file's
  key, and reading and deleting the lock file. Decryption is allowed by the state key's Key Policy only for
  the same lock file object. They do not hold `s3:PutObject` or `s3:DeleteObjectVersion`
  (deployment-identity/ADR-0201 decisions 9 and 11). The environments are separate from the apply environments and allow only deploy branch
  `admin` (ADR-0602 decisions 13-14)
- **It does not join the apply concurrency group.** This workflow has its own group with `cancel-in-progress: false`.
  It neither makes apply runs wait nor cancels them, and unlock runs are serialized among themselves. Safety against apply is
  provided by the following three
  - **Threshold**: it deletes only locks older than the apply job's `timeout-minutes` plus a margin. An apply
    job does not run beyond that time, so the lock of a running apply does not reach the threshold. Age is measured by the
    lock file's `LastModified` recorded by S3. The threshold is a constant in `scripts/aws/tf-local`, and drift from the apply job's
    `timeout-minutes` is checked by the tf-local tests
  - **Condition on the read version**: it deletes only the version it read and judged, with a delete conditioned on its ETag (`delete-object --if-match`).
    If the lock file was replaced after the judgment, the delete fails. That `ci-unlock` deletes in this shape is
    checked by the stage tests of `scripts/aws/tf-local`
  - **Terraform's lock acquisition**: the S3 backend of Terraform v1.17.1 (the version is in `mise.toml`; agreement with `lockFormatTerraform` of `scripts/aws/tf-local`
    is checked by the tf-local tests) creates the lock file with a conditional write using
    `If-None-Match: *` (`lockWithFile`). While the lock file exists, apply's lock acquisition fails, so
    two applies never hold the lock at the same time. No check in the repository looks at this property

  That the group differs from the group of the same root's apply job is cross-checked across workflows by `make oidc-job-lint`
- **New locks are not deleted.** It fails, printing the ID and so on. If there is no lock, it deletes nothing and succeeds
- **It deletes only locks taken by a CI runner in an apply job, a lock-hold job, or a state reimport job.** The apply job takes the lock with plan
  and then applies, and the lock-hold job takes the lock with plan and stops, so it deletes locks whose `Operation` is `OperationTypePlan` or `OperationTypeApply`.
  The state reimport job takes locks with `terraform state rm` (`Operation` is `state-rm`) and `terraform import` (`OperationTypeInvalid`, an
  operation with no kind), so in the workload root (the root holding the VPC BPA reimport entry point) it also deletes those two.
  The reimport job of the management account's identity root takes the lock with `terraform untaint` (`Operation` is `untaint`), so in that root
  it deletes that too. In member-account identity roots it deletes only `OperationTypePlan` and `OperationTypeApply`. A lock whose `Who` does not start with `runner@`, and a lock whose `Operation`
  is not in this per-root set, fail even when old, printing the ID and so on (ADR-0604 decision 8). The lock of a human's local apply
  is removed with `terraform force-unlock` by the person who ran that apply
- **It deletes without specifying a version.** Under versioning this becomes a delete marker, and the deleted lock's version remains for the lifecycle days
  (state-backend/ADR-0103). The log shows the deleted lock's version ID and the delete marker's version ID, so
  the version can be traced from the run's log. A lock without a version ID (outside versioning) is not deleted, and it fails
- **It does not call terraform.** `terraform force-unlock` requires init and reads the lock ID from the lock file, so
  the ID check becomes self-referential and the delete carries no condition
- **The log shows only the lock's ID, Operation, Who, Version, Created, LastModified, elapsed minutes, and version IDs.**
  `Path` (the Bucket name contains the account ID) and `Info` are not shown. `Who` is shown as is only when it is a GitHub-hosted runner's user
  (starting with `runner@`), and otherwise masked — a human's local user name and host name are not written to
  public logs
- **It is not triggered automatically.** A remaining lock is a signal that an apply stopped midway, and before removing it a human looks at the stopped run's
  log. It does not trigger on push either — that would become a path that deletes the lock on every merge
- **After removing it, rerun the apply run that failed on the lock with "Re-run all jobs".** If `admin`'s tip
  commit is unchanged, it passes `refuse-stale`. With "Re-run failed jobs", the succeeded identity root job does not enter the new attempt,
  and the next promotion admission (ADR-0603 decision 40) cannot find success of both identity and workload in the latest attempt
- **Dispatch from `admin`** (`gh workflow run terraform-unlock.yaml --ref admin`). The same holds during a hotfix.
  Refusal of old commits (`refuse-stale`) and the dependency on detection (`unlock-infra-code-gate`) are the same as the apply job.
  The job `if:` does not filter by ref; the branches it can be dispatched from are limited to `admin` only by environments `admin-unlock-identity` and `admin-unlock`.
  GitHub's documentation does not state whether the environment fails or skips a run dispatched from a branch other than `admin`
- **The AWS account ID is placed in secret `AWS_ACCOUNT_ID` of environments `admin-unlock-identity` and `admin-unlock`.** Without it,
  the refusal step fails
- It has no notification. A human dispatches it and sees the result on screen
- The only AWS destinations allowed are the `aws-state` class (STS and S3). The egress `root` names this job too, but
  type destinations are not required of a job that calls only `ci-unlock-*` (the "Runner containment" section)
- The job's shape is checked by `make oidc-job-lint`; that `ci-unlock` either deletes the lock or exits non-zero except when there is no lock, and
  does not delete new locks, replaced locks, unreadable locks, or a human's local apply locks, is checked by the stage tests of `scripts/aws/tf-local`
  with a fake aws

Not guaranteed:

- **That a CI runner's lock belongs to an apply job, a lock-hold job, or a state reimport job.** `Who` and `Operation` are
  values written by the lock's writer, and a lock with the same `Operation` taken outside those jobs by a user starting with `runner@` is also deleted once it exceeds the threshold
- **That an unreadable lock file is removed.** A lock file whose content cannot be read as a Terraform lock, and a
  lock file without a version ID, are not deleted, and it fails. After the temporary IAM user's writes are denied,
  the repository has no procedure to remove them (ADR-0602 decision 9)
- **That the people who can dispatch it are restricted.** Anyone with write permission can dispatch it. No environment reviewer is placed —
  so that it can be removed during an incident even when only one person is available. What executes is only the workflow and
  code at `admin`'s tip, and what it can do is limited to deleting one lock file that exceeds the threshold

### Lock-hold job

For member-account roots, `hold-<env>-identity` and `hold-<env>-workload` of `terraform-lock-hold-<env>.yaml` leave a lock in the same shape,
under environments `<env>-apply-identity` and `<env>-apply` respectively. The branch to dispatch from is `<env>`.

`hold-admin-identity` and `hold-admin-workload` of `terraform-lock-hold.yaml` are dispatched by a human via `workflow_dispatch`,
take the same environment and role as each root's apply job (for the identity root `admin-apply-identity` and apply-identity, for the workload root
`admin-apply` and apply), take a lock on the state of the management account's roots, and leave it without releasing it. One dispatch leaves a lock on both roots,
so applies of both roots stop until the lock is removed after the threshold. The unlock role's permissions (listing, reading, and deleting the lock file, and decrypting it)
are not used until an incident that leaves a lock occurs, so at bootstrap stage 5 the lock this job leaves is removed with `Terraform Unlock`,
evaluating them once for real before an incident (ADR-0604 decision 8). Cancelling an apply run in the Actions UI leaves no lock —
terraform releases the lock on the cancellation signal (SIGINT, SIGTERM) before stopping.

- **The lock is taken by terraform itself.** `CI_HOLD` (`.makefiles/terraform/operation/ci.mk`), after init, confirms that there is no
  lock and then launches in the background a `terraform plan` (`-parallelism=1`) that takes the lock. When a line emitted after the lock is
  taken (a resource's `Refreshing state...` or a data source's `Reading...`) appears in the full plan text, it stops it with SIGKILL.
  The lock file is written by Terraform's S3 backend, so what `Terraform Unlock` deals with is a lock of the same shape as one left by an incident.
  The waiting judgment is owned by `ci-hold-plan` of `scripts/aws/tf-local`
- **It succeeds after confirming the remaining lock.** After stopping, it re-lists the lock files and confirms with `tf-local ci-hold-verify` that a lock remains and that its `Who` is
  `runner@` and `Operation` is `OperationTypePlan`, the shape unlock deletes.
  The log shows the lock's description and the time from which `Terraform Unlock` can delete it (`LastModified` plus the threshold).
  It fails if plan ended before emitting the line, if there is no lock after stopping, or if a lock of an undeletable shape remains. Whichever stage
  it ends at, `ci-hold-plan` stops the background terraform
- **It confirms that there is no lock before launching.** It does not confuse a lock left by a previous apply with the lock this job left.
  If a lock exists, it fails without launching plan
- **It does not apply.** It does not change the state or AWS resources and does not save the plan output. The full plan text does not leave the runner
- **It joins the apply concurrency group.** The group for the whole workflow is literally the same as the apply job's,
  `terraform-apply-admin`, with `cancel-in-progress: false`. It does not run alongside apply competing for the lock;
  it waits behind a running apply. However, GitHub replaces a run waiting in the same group with a run that arrives later.
  If this job is dispatched while an apply run is waiting, that apply run is cancelled without running, with no notification.
  Before dispatching, confirm that there is no running or waiting apply run on `admin` (`docs/setup/bootstrap.md` stage 5 step 6)
- **While the lock is held, that root's apply fails to acquire the lock.** The failed apply is notified, and lock failures are
  not reverted ("Reverting a failed apply"). `Terraform Unlock` can delete it only after the threshold, so until then
  apply is stopped. After removing it, rerun the apply run for `admin`'s tip commit
- **`timeout-minutes` does not exceed the threshold's apply-job time.** If this job lived longer than the threshold, unlock could delete the lock held by a
  living plan. That the `timeout-minutes` of jobs running `make ci-hold-*` is
  at most the threshold of `scripts/aws/tf-local` is checked by the tf-local tests
- **No job with another CI entry point is placed in the lock-hold workflow.** No lock-hold job is placed in the unlock workflow
  either. Otherwise, within the same run, the lock-hold processing and apply or unlock would run side by side (`make oidc-job-lint`)
- **Dispatch from `admin`** (`gh workflow run terraform-lock-hold.yaml --ref admin`). Refusal of old commits
  (`refuse-stale`) and the dependency on detection (`hold-infra-code-gate`) are the same as the apply job. It does not depend on the order, layer, or root
  checks — because it does not apply
- **The AWS account ID is read from secret `AWS_ACCOUNT_ID` of environments `admin-apply-identity` and `admin-apply`.** It is the same secret
  as the apply job's
- It has no notification. A human dispatches it and sees the result on screen
- The allowed AWS destinations are the same class as that root's apply job. `ci-hold-*` is an entry point that calls terraform,
  so it is named by the egress `root` and type destinations are required (the "Runner containment" section)
- The job's shape (role, environment, agreement of the concurrency group with the apply job, trigger, refusal step, entry point) is checked by
  `make oidc-job-lint`; that the lock-hold entry point's stages neither apply, delete, nor write, and do not succeed until the lock is confirmed, is checked by
  the stage tests of `scripts/aws/tf-local` with fake terraform and aws

Not guaranteed:

- **That the time plan holds the lock is long enough for the waiting judgment and SIGKILL.** If it cannot be stopped between plan emitting the post-lock line and
  finishing, no lock remains and the job fails. Dispatching again suffices, but if it fails repeatedly,
  the root's plan is too fast
- **That the provider processes of terraform stopped with SIGKILL stop immediately.** Cleanup is left to the end of the runner's
  job

### State reimport job

`reimport-<env>-workload` of `terraform-reimport.yaml` (`admin`) and `terraform-reimport-<env>.yaml` is dispatched by a human via `workflow_dispatch`,
takes the same environment (`<env>-apply`) and role (apply) as that env's workload root apply job, and, without changing AWS resources, reimports into the state a resource
that the provider tainted even though apply finished as declared on the AWS side (ADR-0602 decision 13).
The target type is VPC Block Public Access. The cause and the conditions for withdrawal are owned by the failure mode table in `usecases/account-baseline/README.md`, and
the procedure from dispatch to rerunning apply by `docs/setup/account-baseline.md` 3.3.

- **It does not take the target region as input.** `CI_REIMPORT` (`.makefiles/terraform/operation/ci.mk`), after init, derives the tainted VPC Block Public Access
  instances from the state via `terraform show -json` (`ci-reimport-targets`) and handles only those regions. If there is no taint,
  it does not read each region's VPC Block Public Access settings, does not change the state, and succeeds (credential confirmation, reading the state Bucket and key,
  init, and reading the state do run). The only trigger is manual dispatch with no inputs (ADR-0602 decision 14)
- **Before changing the state, it confirms that the AWS side is as declared.** For each region it reads `ec2 describe-vpc-block-public-access-options`
  and confirms that the mode is the declared one (`block-bidirectional`) and the state is `update-complete` (`ci-reimport-check`). If even one
  differs, it fails without touching the state. Wait for propagation and dispatch again
- **It fixes only the state.** Just before removing, it re-confirms that the taint is on the same regions as when confirmed, and if not, it fails without touching
  the state. Then for each region it removes the resource from the state (`terraform state rm`) and reimports it as `<region>@<region>`.
  An import without a region writes the provider's default region into the state. It does not succeed until it confirms on the imported state that id, region, and mode are as declared and
  the taint is gone. The judgments are owned by `ci-reimport-targets`, `ci-reimport-check`,
  `ci-reimport-import`, and `ci-reimport-show` of `scripts/aws/tf-local`, and each stage launches only one of terraform or aws
- **It does not apply.** It does not change AWS resources and does not save a plan. The diff after reimport is applied through the usual plan and Policy
  by rerunning the apply run or by promotion
- **It joins the apply concurrency group.** The group for the whole workflow is literally the same as that env's apply job's,
  with `cancel-in-progress: false`. It does not compete with apply for the lock. As with the lock-hold job, dispatching it while an apply run is waiting
  cancels that apply run
- **No job with another CI entry point is placed in the reimport workflow.** No reimport job for another root is placed either, and no
  `strategy` (matrix) is placed on the job. One dispatch rewrites the state of only one root in one job. It is not placed in the unlock workflow
  either (`make oidc-job-lint`)
- **The stderr of terraform and aws is not written to public logs.** terraform's stderr is placed only in the full text inside the runner, and aws failures
  show only fields matching the permitted grammar. Reconciliation failures show only the names of differing fields, not values (ADR-0602 decision 13)
- **Dispatch from `<env>`'s deploy branch** (`gh workflow run terraform-reimport-<env>.yaml --ref <branch>`; for `admin`,
  `terraform-reimport.yaml --ref admin`). Refusal of old commits (`refuse-stale`) and the dependency on detection (`reimport-infra-code-gate`) are
  the same as the apply job. It does not depend on the order, layer, or root checks — because it does not apply
- **A lock left midway can be removed by the unlock job.** Locks of `state rm` and `import` are also deleted by `Terraform Unlock` after exceeding the threshold from S3's `LastModified` (35 minutes: the apply
  job's `timeout-minutes` of 30 minutes plus a 5-minute margin). Only for workload root locks
  ("Unlock job"). This job's `timeout-minutes` is 30 minutes, the same as the apply job (tests of `scripts/aws/tf-local`)
- It has no notification. A human dispatches it and sees the result on screen
- The allowed AWS destinations are the same class as that root's apply job
- The job's shape (role, environment, agreement of the concurrency group with the apply job, trigger, refusal step, entry point, at most one per root) is checked by
  `make oidc-job-lint`; that the entry point's stages do not change the state unless the AWS side is as declared, and do not apply, is checked by the stage tests of `scripts/aws/tf-local`
  with fake terraform and aws

Not guaranteed:

- **That the cause of the taint is a failure of the provider's wait.** The stages look only at whether the AWS-side settings are as declared and whether it is tainted
  in the state. If both hold, taints from other causes are reimported too. Before dispatching, confirm `kind=bpa-default-state`
  in the apply diagnostics

`reimport-admin-identity` of `terraform-reimport-admin-identity.yaml` for the management account's identity root runs the same entry point stage
(`CI_REIMPORT`) with the same environment (`admin-apply-identity`) and role (apply-identity) as the identity root's apply job, and,
without changing AWS resources, removes, among taints left by a CI apply that failed after creation, the taints of addresses declared as recovery targets
(ADR-0602 decision 13). The targets are the permission sets in `identity_recovery` of `conftest/plan/decl.json` and the state keys of members under bootstrap derived from the
`admin-identity` prefix of `state_backend.instances`; the cause and the conditions for withdrawal are owned by the failure mode tables in
`usecases/organization-baseline/README.md` and `usecases/state-backend/README.md`, and the procedure by
`docs/setup/organization-baseline.md` 3.3 and `docs/setup/member-bootstrap.md` 3.2. Of the rules above, taking no input,
not applying, the concurrency group, placing no other entry point, not writing stderr, and the dispatch branch (`--ref admin`) are the same.

- **If there is a taint outside the declaration, it changes nothing.** `ci-reimport-targets` matches every taint in the state against the declaration, and if even one is outside the declaration,
  it stops, printing only the count without addresses. While there is no member declaration (while no account is under bootstrap), taints on member keys
  are also outside the declaration
- **Before changing the state, it confirms that the same entity exists in AWS and has finished creation.** It requires that the permission set is readable by the ARN in the state and has all the state's
  tags (ownership tags) with the same values, and that for a member key the account in the key's ARN matches the account of the declared env among the state's organization accounts;
  then it assumes that account's `OrganizationAccountAccessRole` and reads that the key at the state's ARN is enabled, has no pending deletion,
  and is a single-region customer managed key (`ci-reimport-check`). The management account's own key is not a target
- **It removes only the taint.** Just before removing, it re-confirms that the target address and identifier are as when confirmed, and runs `terraform untaint`
  one at a time. It does not succeed until it confirms on the state after removal that there is no taint and that it points to the confirmed entity (`ci-reimport-import`, `ci-reimport-show`)
- The diff after removal (the member key's alias and Key Policy, etc.) is applied through the usual plan and Policy. For a member key, first remove
  `creating` (`docs/setup/member-bootstrap.md` 3.2)
- An `untaint` lock left midway is deleted by `unlock-admin-identity` of `Terraform Unlock` after exceeding the threshold ("Unlock job")

Not guaranteed:

- **That the cause of the taint is the declared failure mode.** The stages look only at whether, at the declared address, the same entity exists and has finished creation.
  They do not look at the state of permission set assignments or grants, or of the key's alias and Key Policy. A later plan shows those
- That `OrganizationAccountAccessRole` can read the key (this depends on the default Key Policy right after creation), and that the apply-identity role's read
  permissions are sufficient for the actual requests. This has not been confirmed by causing a taint in a real environment

### Drift job

`drift-admin-identity` and `drift-admin-workload` of `terraform-drift.yaml` trigger on the daily schedule and on `workflow_dispatch` with no
inputs, take the plan role under environment `admin-plan`, plan the management account's identity root and
workload root, and detect drift (ADR-0601 decision 12). Detection is a notification; it neither applies nor auto-remediates (decisions 13 and 14 of the same).
Member-account roots are looked at in the same shape by `drift-target-<env>`, `drift-infra-code-gate-<env>`, `drift-<env>-identity`, and
`drift-<env>-workload` of the same workflow, under environment `<env>-plan`.
It has no new role or environment — the plan role's trust condition limits jobs by environment name and does not look at event or ref
(ADR-0602 decision 14).

- **The tree planned is the tip commit of deploy branch `admin`.** What is applied to AWS is the deploy branch's tree, so
  planning the tree of the default branch where the schedule runs would always show unpromoted changes in the diff, indistinguishable from drift.
  `drift-target-admin`, which holds no credentials, fetches the tip commit from git with `make ci-target-drift` (the branch name is derived from
  `branches.json`), and the detection job `drift-infra-code-gate-admin` and the drift jobs check out that commit
  (satisfying ADR-0601 decision 9 with the same commit). Manual dispatch is also done from the default branch, and the tree planned is the tip of the deploy branch,
  not the dispatched ref
- **Roots before promotion are not judged.** Promotion is looked at per root. For each drift entry point in the default branch's tree,
  `drift-target-admin` outputs to `promoted-<env>-<root>` whether the deploy branch tree's `ci.mk` has the same entry point, and the drift job of a root that does not have it (between the merge
  of the change adding the entry point and its promotion) does not run. The report judges on the set excluding roots before promotion, and
  writes the count of roots before promotion to the job summary. Only in a pass where no promoted root exists does it leave the issue unchanged and send no notification.
  Failures of the tree job and the detection job are failures regardless of promotion
- **The judgment is based on one `terraform plan -detailed-exitcode` and two fields of the plan JSON** (ADR-0501 decision 4).
  If `resource_changes` (difference from the declaration) has even one entry or the exit code is 2, it is drift. For `resource_drift` (difference between the previous state and the refreshed
  reality), it excludes only items whose changed top-level attributes are all pairs (resource type and attribute) in the list of ADR-0601 decision 20, and
  if any remain, it is drift. The list is read from the ADR's table by `scripts/lib/ownedattrs`, and if it cannot be read, no judgment is made.
  Items that are merely stale Terraform-internal copies of individual resources of roles and buckets in the same module are also excluded under the condition of ADR-0601 decision 12.
  Deletions and replacements are not excluded even for resource types in the list. Results of `check` blocks (ADR-0601 decision 23) are not read. The plan takes no
  lock (ADR-0604 decision 8) and applies no Policy — because it makes no apply decision
- **The planned commit and tree are recorded.** The drift job writes the checked-out commit and its tree to outputs `planned-sha` and `planned-tree`. The report job (`report`), which holds no credentials, assembles per-root records (`scripts/lib/driftrecord`) from the needs outputs and uploads them as artifact `drift-records-<attempt>`. The drift job cannot call actions after obtaining credentials (`make oidc-job-lint`), so the report job uploads the records. Records are assembled only for jobs whose plan stage finished; other jobs (failed at or before the plan stage, or before promotion) have no record, and the drift report does not stop even with zero records. A clean record is written only when the job succeeded
- **A pass that overlaps with apply is not judged.** It checks for the state lock file before and after plan, and if present, the result is inconclusive. This avoids mistaking
  the in-progress reality of an apply for drift and opening an issue. Inconclusive is notified as failure, and the issue is not changed
- **The result has three values and is read from the positive side.** The drift job writes `clean`, `drift`, or `inconclusive` to `result` in GITHUB_OUTPUT,
  and turns the job red on `drift` and `inconclusive`. The report job `report` reads as clean only a job that succeeded with `result == 'clean'`,
  and reads a job that failed with `drift` as drift. Everything else (empty result, skip, cancellation, failure of the detection job or the tree job) is
  failure. Drift is made red so that a pass whose outputs did not arrive falls into failure notification instead of silently disappearing while green
- **The issue shows only per-root counts and the run URL.** The issue "Terraform Drift Report" is open while drift exists and
  closed when it disappears. The body also holds a SHA-256 marker of the drift set, so the next pass can tell when the set changed. The previous report read is only
  an open issue with the same title, created with `GITHUB_TOKEN` (author `app/github-actions`), whose body starts with the upsert-report-issue marker
  (confirmed by both `gh issue list --author` and `ci-drift-report`). A marker in the body of an issue anyone can open is not allowed to stop notifications.
  In a pass where the list of open issues reaches the `--limit` count, the previous report may be missed, so the report job fails. The addresses of changing resources
  (as in the plan job, `lib/publicdiag` masks keys other than role names, regions, and integer indexes) and
  the names of changed top-level attributes are written only to the drift job's job summary. Attribute values are written nowhere. In a pass where plan failed,
  the job summary holds diagnostics with only the fields of the permitted grammar, as in the plan job. The full plan text is placed, as in the plan job, under `branch/admin/` in the plan output
  Bucket, and the log shows only the key, SHA-256, version ID, and diagnostic rows
- **Notifications go to the critical deploy channel only when the drift set changes.** When it newly appears, changes, or resolves,
  `notify-drift` sends in detection mode; while the same set continues, nothing is sent. Failure, cancellation, and inconclusive are sent every time by `notify-failure`.
  A run in which the report job did not run (cancellation) is also sent as failure
- **The marker is written after the notification is delivered.** `report` writes the issue with a body that keeps the marker as before (a newly opened issue has no marker;
  in a resolved pass it does not close the issue). Only after `notify-drift` succeeds does `mark-report` set the marker to this pass's set value (in a resolved
  pass it closes it). In a pass whose notification was not delivered, the marker stays as before, and the next pass notifies the same set again
- **It does not join the apply concurrency group.** The group for the whole workflow is `terraform-drift` (`cancel-in-progress: false`),
  different from the groups of the apply, unlock, and lock-hold workflows. In the same group, a waiting drift run and an apply run could cancel
  each other
- **The AWS account ID is read from secret `AWS_ACCOUNT_ID` of environment `admin-plan`.** It is the same secret as the plan job's.
  `refuse-off-default`, before credentials are obtained, confirms that the trigger is schedule or manual and that the ref is the default branch,
  and fails otherwise. The `*-plan` environments have no approvers and no wait timer (`make repo-settings-check` reconciles the actual settings).
  Giving them those would stall the scheduled job awaiting approval
- The allowed AWS destinations are the same class as that root's plan job. `ci-drift-*` is an entry point that calls terraform, so it is named by the egress
  `root` and type destinations are required (the "Runner containment" section)
- A change that adds a root includes that root's drift job (`make ci-drift-<env>-<root>`) and the notification declaration for its channel in the same change.
  The root coverage of `make oidc-job-lint` requires exactly one drift job per root
- The job's shape (trigger and once-a-day schedule, environment and role, refusal step, denial confirmation, jobs waited on, checked-out
  commit, `if:`, concurrency group, existence and `if:` of the report job, the two notifications, and the marker-writing job) is checked by `make oidc-job-lint`; the judgment and not writing values are checked by the
  stage tests of `scripts/aws/tf-local` with fake terraform and aws

Not guaranteed:

- **That the scheduled drift runs run.** GitHub's schedule is delayed under high load and can be dropped, and in public repositories it is
  disabled after 60 days of inactivity ("Events that trigger workflows" in GitHub's documentation). A missed pass is picked up by the next. When it is disabled,
  a push-triggered watcher stops at the same time, so placing a watcher inside GitHub only moves the shape of the failure. The way to notice is issue
  updates and the run list
- **That resources created outside Terraform and in neither the declaration nor the state are detected** (including missed imports). plan does not handle them
  (ADR-0601's non-guarantees)
- **That an apply that ran and ended only during the plan overlapped.** The lock file is looked at only before and after plan, so an apply that started and
  ended in between is not seen. That pass's drift is re-confirmed by the next pass against the reality after the apply
- **That the `sub` of the OIDC token of a schedule run takes the environment form.** GitHub's documentation gives the `sub` of a job referencing an environment
  the environment form, and its example is `workflow_dispatch`. schedule is not named
- **That `drift-target-admin` can fetch the deploy branch when the repository is private.** checkout leaves no credentials
  (`persist-credentials: false`), and this job's git has no authentication
- **That the issue written to is the previous report.** upsert-report-issue selects the open issue by title only (the same
  existing convention as other report workflows). If another principal opens an issue with the same title first, the report and marker may be written to that issue. The side that reads it as the previous report
  narrows by the author and marker above
- **That a pass in which `mark-report` failed is notified.** The marker stays as before, so the next pass notifies the same set again

### Reverting a failed apply

When an apply job of `terraform-apply.yaml` fails after evaluating the commit's declaration against AWS, `revert-plan`
decides whether to prepare a revert branch that returns the declaration to the commit of the last successful apply, and `revert-push` pushes it.
A human opens the Pull Request from the notification's URL and reverts through the usual path (checks, review, and merge into the release line, then promotion to `admin` and
apply). CI does not create
the Pull Request and does not merge it. It does not re-apply the previous commit. The decision is owned by ADR-0601 decisions 17-19, and this section owns
the operational details.

- **The identity root's apply job writes the result after the retry to outputs.** When the first apply has the shape in which only requests allowed by a change of permissions effective on its own role
  (an inline policy, attaching a managed policy, the version of an attached policy) can be rejected due to IAM propagation delay, the retry stage from `ci-retry-arm` retries exactly once within the same job
  (ADR-0601 decision 17; the conditions are in `tf-local/` of `scripts/README.md`). `failure` and the apply step's result are that final result;
  if it recovered, revert and the workload apply's wait read it as success, and if it did not recover, `failure` is passed to the next stage as `apply` (or `timeout` if the second apply was cut off)
- **Only failures that can be caused by the commit's content are reverted.** The apply entry point (the stages of `scripts/aws/tf-local` launched by `CI_APPLY` in `.makefiles/terraform/operation/ci.mk`)
  writes the failed stage to the apply job's outputs `failure`, and `scripts/aws/apply-revert` reads it. plan, Policy, apply, and
  apply cutoff are reverted. Failures in preparation up to init, in acquiring the lock for plan and apply, and after apply finished (including writing to the full text
  storage), and `refuse-stale` refusal, credential failure, and failures of detection, order check, and layer check (none of which reach the apply
  step) are not reverted. A stage that failed earlier is not overwritten even if the full text cannot be placed afterwards.
  If the apply step's result or the failed stage cannot be received, `revert-plan` fails instead of reading it as out of scope
- **The range reverted is every first-parent merge from the commit of the last successful apply to the failed commit.**
  A waiting run is replaced by a run that arrives later, so one apply can include multiple merges. The last successful commit is
  the commit of the newest run, among runs triggered by a push to the same deploy branch (`admin`), whose apply jobs succeeded, read from Actions
  run and job records (environment deployments are not read, because a principal with `deployments: write` can create them via the API).
  Not in the most recent 100, not an ancestor, unreachable by the first-parent chain, a non-merge commit in between, the same tree, a conflict or tree mismatch when reverting the range in a temporary
  worktree — in every one of these cases it prepares nothing and notifies the reason.
  If the trees are the same, the cause of the failure is not in the commit's content, and no next revert is created even if the apply after merging the revert fails
- **The revert is not created on `admin`; it is created on the release line commit carried by the failed merge and targets the default
  branch** (ADR-0601 decision 17). The tip `H` of `admin` is a promotion merge, and its second parent `H^2` is the release line
  commit it carried. `revert-plan` confirms that the default branch is a `from` line of `admin`, that `H^2` is an ancestor of
  `origin/<default-branch>`, and that the tree of `H^2` matches the tree of `H`
  (the same judgment as `deploy-source-check-admin`). Then it reverts the merges in the range on top of `H^2`, newest first, with `-m 1`, and
  checks that the tree matches the tree of the last successful commit. If any of these does not hold, it prepares nothing and notifies the reason —
  an apply that failed during a hotfix also falls here, and a human prepares it after the hotfix is closed. The Pull Request opened by the notification's URL
  targets the default branch, and the merged revert is carried to `admin` by promotion. If the tip of the release line has advanced beyond `H^2`,
  the revert Pull Request may conflict, and a human resolves it on the Pull Request
- **When the first apply of `admin` fails, no revert is prepared.** There is no successful apply run, so
  `revert-plan` notifies the reason. A human either fixes it on the release line and promotes, or opens a Pull Request that performs
  `git revert -m 1 <failed-admin-merge>` on top of the release line's tip, merges it, and then promotes
- **When the identity root's apply fails due to propagation delay of permissions added in the same apply, rerun instead of using revert.**
  A change that adds a role or Bucket writes apply-identity's inline policy before creating it, but if the creation is evaluated before that write
  propagates into IAM evaluation, it fails with `AccessDenied` (the verification method in usecases/deployment-identity/README.md).
  The failed stage is `apply`, so a revert branch is prepared and a notification arrives, but do not open that Pull Request. Rerun with
  "Re-run failed jobs" on the run's screen (if `admin`'s tip is the same commit, it passes `refuse-stale`), and when it turns green, delete
  the prepared `revert/apply-<run>` branch. If the rerun also fails with the same `AccessDenied`, it is not propagation delay, so
  stop and decide whether to use the notified revert
- **The judgment is owned by `revert-plan`, and only `revert-push` holds a write token.** `revert-plan` has
  `contents: read` and `actions: read`, actually reverts the range in a temporary worktree to confirm the tree match, and also checks whether a branch with the same name
  exists. `revert-push` has only `contents: write`, installs no tools, passes the fixed commits to a single `git revert` in the same order `revert-plan` confirmed,
  and pushes without `--force`. The token is handed by gh's credential helper from
  `GH_TOKEN` for that one push only. The job's shape is checked by `make contents-write-lint`, and the revert range, order, and `-m 1` by
  the tests of `scripts/aws/apply-revert` on the `revert-plan` side. The push entry point (`apply-revert.mk`) only calls git and gh
  in a fixed order and has no tests (ADR-0702 decision 25)
- **The branch name is determined from the `revert` prefix in `branches.json` and the run number** (`revert/apply-<run>`).
  A rerun of the same run gets the same name, and if a branch with the same tree exists, it only notifies without pushing. The declaration is read by `repo-settings` and
  `apply-revert` with the same reader (`scripts/lib/branchdecl`), and if the prefix is missing or overlaps `lines`, both fail
- **CI cannot push a range that reverts `.github/workflows/`.** `GITHUB_TOKEN` cannot hold the workflows permission.
  Running the `make apply-revert REVERT_HEAD=… REVERT_COMMITS='…' REVERT_BRANCH=…` included in the notification locally
  as is pushes the same revert with local credentials
- **Subsequent applies are not stopped.** Even if another promotion enters before the revert is merged, that apply runs. apply applies the whole tree at `admin`'s
  tip, so if it succeeds, Git and the real environment agree and the prepared revert is no longer needed. If it fails, the next
  revert is recomputed from the last successful commit and includes the previous revert. To stop, do not merge the Pull Request targeting `admin`
- **The notification arrives separately from the failure notification.** `notify-revert` sends to the critical deploy channel, in detection mode, the URL to open the Pull Request,
  the local command, or the reason it was not prepared. The failure notification (`notify-failure`) does not wait for the revert jobs.
  It is not sent for failures outside revert's scope
- **When a root is added, add its apply job to the revert judgment.** Add it to the `needs` of `revert-plan`, to
  `needs.<job>.result == 'failure'` in its `if:`, and to the step's `APPLY_REVERT_RESULTS` (per-job result, apply step result, failed stage),
  and add it to the `needs` of `notify-failure`, and add a job that notifies that job's success. `APPLY_REVERT_WORKFLOW` is
  the file name of that workflow itself. Missing or extra entries are failed per workflow by `make oidc-job-lint`. The last successful
  commit becomes the commit of a run in which every named apply job succeeded. A skipped job (such as the workload root job that was waiting when the identity root's
  apply failed) counts as having nothing to revert, and the judgment is made on the other jobs' failures.
  Revert is per commit, so even if only one root fails, the successful side's changes are reverted too
- Old revert branches are not deleted automatically. After a later apply succeeds, a human deletes them

Not guaranteed:

- **That the revert's apply succeeds.** If the revert includes deletion of a stateful resource, it can fail on `plan.stateful_protection`.
  It also fails for the same reason when a Bucket Policy rejects the CI role (the diagnostics section of `docs/setup/bootstrap.md`)
- **That `GITHUB_TOKEN` rejects pushes that change `.github/workflows/`.** That workflows is not in the permission list has been
  confirmed in the documentation, but the rejection itself is not in the official documentation. If it is not rejected, `revert-push` simply pushes
- **That required checks run without awaiting approval on a Pull Request a human opened from the URL.** Runs for events raised by `GITHUB_TOKEN`
  require approval, but the one opening the Pull Request is a human. There is no instance yet of going through this path
- **That a failed job's outputs are passed to subsequent jobs.** If they are not, the apply step's result is empty, and `revert-plan`
  fails and it surfaces in a notification. It does not silently stop working
- **That a revert branch is prepared when the first run after adding an apply job fails.** The last successful commit is
  searched for among runs in which every named apply job succeeded, so if the added job has never succeeded, there is nothing to revert to, and
  it notifies the reason it was not prepared. That run's failure is fixed by a human after the notification
- **That the `contents: write` token cannot write to tags and unprotected branches.** It can write only during `revert-push`,
  and what runs is only `make ci-revert-push` of the tree merged into `admin`

## ops-migrate jobs

`ops-migrate-<env>.yaml` performs AWS writes outside the Terraform declaration ([ADR-0606](../../docs/adr/0606-out-of-band-aws-operations.md)),
dispatched once at a time by the owner via `workflow_dispatch` with a selected mode. There is one workflow for each of the six envs dev, admin, security, log-archive, stg, and prd. The procedure is owned by
[`docs/setup/ops-migrate.md`](../../docs/setup/ops-migrate.md).

| mode | job | environment | permissions | What it does |
| --- | --- | --- | --- | --- |
| (all) | `ops-infra-code-gate` | None | `contents: read` | `make infra-code-gate`. Credential-taking jobs wait for its success |
| `plan` | `plan` | `<env>-ops-plan` | `contents: read`, `id-token: write` | `make ci-opsplan-<env>`. Checks the migration file, observes preconditions read-only, and places the manifest in the ledger Bucket |
| `approve` | `approve` | `<env>-ops-approve` (with approvers) | `contents: read` | Holds no credentials. Receives approval, confirms the shape of the inputs, and succeeds. Used only when the manifest has `approve` lines. Workflows of envs that treat a deploy branch merge as approval do not have it |
| `apply` | `apply` | `<env>-ops-apply` (with approvers in envs that have approvers) | `contents: read`, `id-token: write`, `actions: read` | `make ci-opsapply-<env>`. Sends the approved manifest lines and records intent and result |
| `verify` | `verify` | `<env>-ops-verify` | `contents: read`, `id-token: write` | `make ci-opsverify-<env>`. Reconciles the records against CloudTrail management events |

Each mode is a separate run because apply checks the title and approval of **its own run**, and the re-confirmation of approve lines as the title and approval of **a different run**
(ADR-0606 decision 12). An env that treats a deploy branch merge as approval (currently dev) treats the merge into the deploy branch as approval and has neither the approve mode nor
environment approval. That env's apply checks and records its own run's title and the OIDC token's `environment`, `ref`, `sha`, and
`actor`. The outputs of the previous run (plan's `manifest_key`, `manifest_digest`, `manifest_version_id`,
`execution_id`, and in envs with approvers `approve_line_digests` and the approve run's ID) are passed by the owner as inputs of the next dispatch. Artifacts and job outputs are not used.

The shape is as follows.

- **The run title (`run-name`) is built with a one-line expression.** apply is `ops-apply <env> <execution-id> <digest> <version-id>`, approve is
  `ops-approve <env> <execution-id> <digest> <version-id> <line-digest>...`, and the others are `ops-<mode> <env>`. ops-migrate's
  apply confirms that its own run is in progress and its title exactly matches the apply form of this manifest; in envs with approvers,
  that it received approval for `<env>-ops-apply`; and if there are approve lines, that the re-confirmation run is a different run, ended in success, has a title exactly matching the set of line digests,
  and received approval for `<env>-ops-approve`. For reading titles and approvals, only the apply job holds a `GITHUB_TOKEN` with `actions: read`
- **Inputs are passed via the step's `env:` and not expanded into `run:`.** The entry point step's `env:` may hold only names the entry point reads
  (`CI_ACCOUNT_ID`, `CI_OPS_*`, and apply's `GITHUB_TOKEN`). plan's execution ID is
  `gh-${{ github.run_id }}-${{ github.run_attempt }}`, and a plan re-run creates a different manifest
- **Values are passed from environment secrets.** `AWS_ACCOUNT_ID` and `OPS_LEDGER_BUCKET` are placed in the plan, apply, and verification environments, and
  `OPS_LEDGER_KEY_ARN` only in the verification environment. The Bucket name and key ARN contain the account ID, so they are not placed in the declaration
- **No concurrency is placed.** When a new run queues in the same group, the existing pending run is cancelled and replaced. GitHub's documentation does not state whether an apply run
  awaiting approval counts as pending, and it could be silently cancelled by a later dispatch. Mutual exclusion of attempts is owned by
  the ops-migrate records (`If-None-Match` on `attempt-<k>`)
- **The branches it can be dispatched from are limited by the environment.** The `deploy_from` of the ops environments is that env's deploy branch (`deploy-branch`), and
  `can_admins_bypass` is false. The role's trust condition limits jobs by environment name (ADR-0602 decision 14), so
  jobs of unmerged workflows cannot assume the role and cannot receive re-confirmation approval either
- **The approver is the single owner.** The approvers of `<env>-ops-apply` and `<env>-ops-approve` in envs with approvers are placed by `make setup-environments-apply`, which resolves the symbol
  `repository-owner` in `environments.json` to the owner's ID, and checked by `make repo-settings-drift`
  (ADR-0603 decision 49). `prevent_self_review` is false, and the owner approves their own dispatch

Rerun handling:

- **A plan re-run creates a new manifest.** The execution ID includes the attempt, so the previous manifest remains unused
- **ops-migrate refuses an apply re-run.** If the `run_attempt` of the OIDC token passed to STS is not 1, it stops before touching the approval records and
  the ledger Bucket. Resumption is done by a new dispatch with the same inputs. The history check before resumption and the resumption types are
  owned by ADR-0606 decision 14
- **Pending reconciliation is waited out by dispatching again with the same inputs.** Dispatch verify at least 15 minutes after apply ends. A verify before CloudTrail
  delivery catches up fails as pending reconciliation. In that case, dispatch verify again with the same inputs

Checks:

- The job's shape is checked by `make oidc-job-lint` (the `oidc-job-lint/` row of [`scripts/README.md`](../../scripts/README.md)).
  ops jobs do not use `ci-aws-credentials` or `ci-assume-denied`, run the entry point exactly once, have an environment matching the entry point's
  `<env>-<role>`, trigger only on `workflow_dispatch`, only the apply job holds `actions: read`, and `run:` is
  only the entry point. The `<env>-ops-approve` job holds no id-token and no CI entry point, and one workflow holds only one env's entry points and
  re-confirmation. There is exactly one approve job in the workflow of an env with approvers, and zero in the workflow of an env that treats a deploy branch merge as approval.
  It also checks that the environment of a job that takes no credentials is in the declaration
- The allowed destinations are the `aws-ops` class for plan and apply, the `aws-ops-trail` class for verify, and base only for approve
  (the "Runner containment" section)

Not guaranteed:

- **That exit codes distinguish unknown result from pending reconciliation.** Through make, ops-migrate's exit codes 3 (unknown result) and
  4 (pending reconciliation) both become failure 2. Which one it is is read from the last line of the log
- **That a `GITHUB_TOKEN` with `actions: read` can read a run's approval list.** The documentation says "anyone with read access can use" it,
  but does not state its correspondence to `GITHUB_TOKEN` permissions. Confirm on the first apply in an env with approvers

## Result comments

Pull Request comments are **created only when a check has something to report.** If every passing check
left a comment, things nobody asked about would pile up and bury the one comment that has something to say.

The verdict is carried by the `status` of `upsert-pr-comment`. Only the string `success` suppresses comment creation;
any other value — including the empty string a cut-off job leaves — creates a comment.
In a required check, the job `comment` posts it, not the job that ran the check ("Check workflows").

**Silence is not a report of a fix.** `success` suppresses *creation*, not updates. A check that failed on the previous push
overwrites its own red comment in place with the green result. The reader learns that the failure was resolved
in the place where it was reported — not by noticing an absence.

**The verdict is derived from the positive side.** If a preceding step emits a `status`, pass it; if the clean state is expressed by a count or
flag, test that value itself (`steps.<id>.outputs.count == '0' && 'success' || 'findings'`).
Do not test the findings side. The difference shows **when the producing step did not run** —
the output becomes empty, which is not the clean value (the same holds for a job output handed to `comment`), so the check reports instead of falling silent. Written the other way round, every run that ended midway
looks like a pass.

## Job cutoff

A job can stop without reaching a verdict — timeout, cancel, runner failure. What the Pull Request then shows
is determined not by the nature of the tool that was running but by how the job and the comment step are declared.
**And every default here is on the wrong side.** `make actions-cutoff-lint` imposes the rules below.

**A step that calls `upsert-pr-comment` must be reachable even after cancel.**
Actions prepends an implicit `success() &&` to an `if:` that contains no status check function. A cut-off job
skips the comment step and leaves no trace on the Pull Request — while `Fail if …` usually has
`always()`, so the check turns red. **A red with no readable reason is worse than either half.**
The condition needs `always()` or `cancelled()`. `failure()` does not qualify — it is
false in a cancelled job. The same holds for the `if:` of a job that comments and waits for other jobs with `needs`:
without it, the failure of the awaited job skips the comment too.

**Absence of the body file is reported as a cutoff, not as a step failure.** A job cut off early does not reach the step that writes the file,
so absence is the normal shape of exactly the case in which the comment must survive.
`upsert-pr-comment` emits a cutoff notice and replaces the caller's heading — no title the caller set can explain a body
stating that the job did not run.

**Absence is only half of the check, so the caller also passes a cutoff heading.** Many check steps
stream output to the body file with `tee` and set `title` later from the exit code. A job cut off midway through the check
leaves **a half-written file**, which the action cannot distinguish from a finished one. The caller
carries the other half with `${{ steps.<id>.outputs.title || '## ⚠️ <check>: CUT OFF (no result produced)' }}`
(`needs.<job>.outputs.<name>` when another job comments).
Beware a GitHub expression trap — `cond && '' || X` always becomes `X`. The empty string is falsy, so put the heading on the
truthy side.

**Every job has `timeout-minutes`.** Without it, a job runs up to GitHub's default of 360 minutes, and one hang
holds a runner for six hours. The value is the measured maximum × 3 rounded up to a multiple of 5 minutes, with a floor of 10 minutes. A job with no completed run
yet gets 15 minutes.

| job | Minutes | Reason it departs from the formula |
| --- | --- | --- |
| `go-test.yaml:go-test` | 20 | Measured about 5 minutes |
| `terraform-gates.yaml:tf-validate-test` | 45 | Measured about 15 minutes. One run was cut off at 15 minutes, and its duration is not included in the measurement |
| `terraform-gates.yaml:tf-policy-rego`, `terraform-gates.yaml:tf-policy-plan` | 45 | Measured about 14 minutes when the Rego tests and plan ran in one job |
| `terraform-gates.yaml:tf-policy` | 15 | No completed run yet (a job that only gathers shard reports) |
| `terraform-gates.yaml:tf-lint` | 15 | Measured about 4 minutes |
| `terraform-gates.yaml:tf-fmt-check`, `infra-code-gate.yaml:infra-code-gate` | 10 | Measured under 3 minutes |
| `notify.yaml:notify`, `tool-outdated-report.yaml:report`, `partitions-drift-report.yaml:report`, `closed-loop-weekly.yaml:weekly` | 15 | No measurable completed run |
| `go-test.yaml:test-mapping` | 15 | Same as above (new) |
| `repo-lint.yaml:repo-lint` | 30 | No completed run yet. Runs in sequence, in one job, the light checks that read the whole tree or the declarations (the parts are the repo-lint parts in `.github/settings/checks.json`). Set to the sum of the recent durations (1-2 minutes) of each job before they were bundled, allowing for preparation reduced to once |
| `go-lint.yaml:go-lint`, `go-lint.yaml:go-fmt-check` | 15 | Same as above (new) |
| `deploy-gate-<env>.yaml:detect-infra-code`, `plan-gate.yaml:detect-infra-code`, `terraform-apply.yaml:apply-infra-code-gate`, `terraform-apply.yaml:apply-resource-order-check`, `terraform-apply.yaml:apply-layer-check`, `terraform-apply.yaml:apply-root-check` | 15 | Same as above (new) |
| `removal-gate.yaml:select`, `plan-gate.yaml:select`, `repo-lint.yaml:select` | 10 | No measurable completed run (new). Runs only the change judgment (`make ci-changes`) |
| The job `comment` of each required check | 10 | No measurable completed run (new). Only downloads the body and posts it. A job of the same work in another workflow took at most 87 seconds in its six most recent runs |
| `pr-gate.yaml:gate` | 70 | Longer than the 60-minute polling limit of `make ci-gate-poll`, so that the gate reaches its own verdict before the job is cut off |
| The 3 jobs of `terraform-unlock.yaml` | 15 | Same as above (new). Unlike the apply job, does not call terraform |
| `terraform-apply.yaml:revert-plan`, `terraform-apply.yaml:revert-push` | 15 | Same as above (new). Does not call terraform |
| The 2 plan body jobs of `deploy-gate-admin.yaml`, the 2 apply jobs of `terraform-apply.yaml`, the 2 drift jobs of `terraform-drift.yaml` | 30 | Calls the AWS API. Set shorter than the role session (3600 seconds) |
| `terraform-plan.yaml:plan-admin` | 45 | Plans two roots in succession within one role session. Set shorter than the session (3600 seconds) |
| Member-account env jobs of `terraform-{plan,apply,unlock,lock-hold}-<env>.yaml`, `deploy-gate-<env>.yaml`, `terraform-drift.yaml` | Same as the admin job with the same role | Same as above |
| The judgment jobs of `deploy-gate-<env>.yaml` (`plan-<env>-identity`, `plan-<env>-workload`) | 15 | No measurable completed run (new). Runs only the judgment |
| `terraform-drift.yaml:drift-target-admin`, `terraform-drift.yaml:drift-infra-code-gate-admin`, `terraform-drift.yaml:report`, `terraform-drift.yaml:mark-report` | 15 | No measurable completed run (new) |
| The 3 jobs of `sonarcloud.yaml` | 15 | Same as above (new) <!-- sonarcloud:line --> |
| `sonarcloud-branch.yaml:scan` | 15 | Same as the scan and analysis wait of `sonarcloud.yaml:sonarcloud` (new) <!-- sonarcloud:line --> |
| `sample-remove-check.yaml:sample-remove-check` | 15 | Measured about 2 minutes <!-- remover:line --> |
| `sample-remove-scan.yaml:partial-removal` | 25 | No measurement of a completed run (new). Runs in sequence five removals and the declaration and generated-artifact checks on two trees with only one area removed <!-- remover:line --> |
| `sample-remove-tree.yaml:removed-tf-validate-test`, `sample-remove-tree.yaml:removed-tf-policy` | 45 | No measurement of a completed run (new). On the removed tree, runs the same scope as `terraform-gates.yaml:tf-validate-test`, and the scope of `tf-policy-rego` and `tf-policy-plan` combined into one job. Each limit is set the same as the corresponding job <!-- remover:line --> |
| `sample-remove-scan.yaml:removed-tf-lint` | 15 | No measurement of a completed run (new). On the removed tree, runs the same checks as `terraform-gates.yaml:tf-lint` (excluding moved-detect, which compares against the first parent) and `infra-code-gate.yaml:infra-code-gate` <!-- remover:line --> |
| `sample-remove-scan.yaml:removed-iac-scan` | 45 | No measurement of a completed run (new). On the removed tree, runs the four Security tools (each job's limit is 15) in sequence in one job <!-- remover:line --> |
| `checkov.yaml:checkov`, `kics.yaml:kics`, `semgrep.yaml:semgrep`, `trivy-secret.yaml:trivy-secret` | 15 | No measurable completed run (new) |
| `image-scan.yaml:scan` | 45 | No measurable completed run (new). The go_tools stage installs nearly 20 tools with mise before building the image |
| `image-scan.yaml:upload` | 10 | No measurable completed run (new). Only uploads SARIF |
| `secret-scan.yaml:secret-scan` | 30 | Measured on Pull Requests only. The weekly run (called by `secret-scan-schedule.yaml`) scans the whole history and has no completed run. Runs gitleaks and trufflehog (15 each) in sequence in one job. The limit is their sum |
| `scorecard.yaml:scorecard` | 15 | No measurable completed run (new) |
| `trivy-fs.yaml:trivy-fs` | 20 | Runs the vulnerability scan and the license inventory (10 each) in sequence in one job. The limit is their sum |
| `codeql.yaml:analyze-go` | 30 | No measurable completed run (new). Builds `scripts/` before analyzing <!-- github-code-security:line --> |
| `codeql.yaml:analyze-actions` | 15 | No measurable completed run (new) <!-- github-code-security:line --> |
| `codeql.yaml:upload` | 10 | No measurable completed run (new). Only uploads SARIF <!-- github-code-security:line --> |
| `agent-config-scan.yaml:scan` | 10 | No measurable completed run (new). A local scan takes under 1 minute |
| `go-fuzz-schedule.yaml:go-fuzz` | 30 | No measurable completed run (new). Runs 60 seconds per target in sequence |
| `deploy-gate-<env>.yaml:deploy-source-check-<env>` | 15 | Same as above (new) |
| `api-budget.yaml:api-budget` | 15 | Same as above (new) |
| `ops-migrate-<env>.yaml:apply`, `ops-migrate-<env>.yaml:verify` (six envs) | 30 | No measurable completed run (new). apply performs read, record, and send in sequence per line, and verify queries each region in the manifest's region set at intervals of 500ms or more. Set shorter than the ops role session (3600 seconds) |

A job that starts touching its limit has outgrown its measurement. Do not nudge the number; re-measure and reapply the formula.
A job that calls a reusable workflow cannot have `timeout-minutes` (the key is invalid), so the check excludes it, and
the limit is held by the called job.

The three rules live in one check because they are not three policies — a job without a limit
produces cutoffs, and the two comment rules make them readable. Fixing only one of them improves
nothing for the Pull Request.

## Notification triggers

Notifications are split into four channels by recipient. The two deploy channels are split by the environment's role ([ADR-0604](../../docs/adr/0604-state-split-by-apply-role.md) decision 1).

| Channel | What it sends |
| --- | --- |
| Security | Failures and detections of the scheduled scans (`govulncheck-schedule.yaml`, `secret-scan-schedule.yaml`, `trivy-fs-schedule.yaml`, `trivy-secret-schedule.yaml`, `zizmor-schedule.yaml`) and of `scorecard.yaml`; weekly failures and cancellations of `image-scan.yaml` (findings go to the job summary and an artifact); weekly failures and cancellations of `agent-config-scan.yaml` (findings go only to the job summary and an artifact) |
| Security (CodeQL) | Weekly failures and cancellations of `codeql.yaml` (findings go only to code scanning) <!-- github-code-security:line --> |
| critical deploy | Successes and failures of the applies of the management account (admin), security, log-archive, and production (prd), and changes and failures of drift detection |
| promotion deploy | Successes and failures of the applies of the intermediate stages on the way to production (dev, stg). Drift goes to critical regardless of env |
| Maintenance | Failures of the upstream report (`partitions-drift-report.yaml`), scheduled verification (`scheduled-verify.yaml`), the weekly aggregation of agent work observations (`closed-loop-weekly.yaml`), and the weekly reader fuzzing (`go-fuzz-schedule.yaml`) |

critical covers environments whose breakage affects other environments. Production affects users; the management account affects every environment through the state backend and the CI
roles; security and log-archive affect every environment through organization-wide detection and audit evidence. When adding an env, assign it to the channel that matches its role.

The secret names per channel and the channel of each job that calls `notify.yaml` are declared by
[`.github/notify-channels.toml`](../notify-channels.toml). `make notify-channel-lint` (included in `make actions-lint`)
confirms that every job calling `notify.yaml` passes its channel's secret, and fails on calls not in the declaration
and on declarations with no call.

- **The channel is selected by the secret the caller passes to `slack-webhook-url` of `notify.yaml`.** An Incoming Webhook
  fixes the destination channel per URL, so `notify.yaml` has one secret input. Notification jobs
  have no environment, so the secret is a repository secret
- **A channel whose secret is unset emits a notice and skips delivery. It does not send to another channel instead** — `notify.yaml`
  has no fallback destination, so a critical notification cannot be misdelivered to another channel's destination
- **deploy notifies success too. Scans do not notify success** — a deploy success is a record of what was applied when, while
  a scan success is merely a report that nothing happened. An apply with no changes is also notified as success, carrying the plan count line
  (`No changes.` or `Plan: …`) so that whether anything changed can be told apart. The count line is passed via the apply job's
  outputs and contains no terraform output

Scheduled scans (weekly) are held by `<x>-schedule.yaml`, which calls the check workflow `<x>.yaml` via `workflow_call`. The check
workflow has no notification; `<x>-schedule.yaml` calls `notify.yaml`, only on the schedule trigger, when the result of the called job (the per-check status if the called workflow outputs one,
or the result of the whole called job if empty) is `failure` or `cancelled`. A Pull Request failure is visible to its author. **A schedule failure is visible to no one** — that is
why notifications exist. `cancelled` is included because a job killed by timeout or runner failure reports that rather than
`failure`.

The name and `if:` shape of the notification job in `<x>-schedule.yaml` are checked by `make notify-channel-lint`. Failure mode is named `notify-failure` (`notify-failure-<check>` if there are multiple checks),
and detection mode `notify-detection`; `notify-failure-<check>` looks at the status ending in `<check>-status`, and
the others look at the remaining status. `if:` is written as a one-line conjunction; terms may be reordered but neither added nor removed.

Report-only scans keep the job green even with findings, so failure mode never fires. They
call `notify.yaml` in detection mode, naming the actor, ref, commit, and the findings themselves. In every mode,
if the webhook secret is unset, delivery is skipped and the run stays green — a freshly created repository is not
failed by notifications it cannot send.

Which triggers emit detection notifications is determined by who the right recipient is. For vulnerability scans it is the scheduled run
only. On a Pull Request, the findings are already in a comment addressed to the author who brought them in. **Weekly findings are
newly published advisories against code that is standing still, and left alone they reach no one.**

| workflow | Firing condition | Trigger |
| --- | --- | --- |
| `trivy-fs-schedule.yaml` | CRITICAL / HIGH / MEDIUM with a fixed version | schedule |
| `govulncheck-schedule.yaml` | Known vulnerabilities reached by call paths of the operations tooling's (`scripts/`) Go code | schedule |

`tool-outdated-report.yaml` does not call `notify.yaml`; it writes to an issue that versions newer than the declaration exist upstream.
`partitions-drift-report.yaml` writes to an issue the drift between the copy and upstream, and the fact that it could not compare with upstream, and in a pass where it could not compare
it also fails the job. A pass that fails at a stage before writing to the issue (setup, egress, checkout) does not appear in the issue, so the schedule failure is
notified to the maintenance channel.

`terraform-drift.yaml` sends to the critical deploy channel in detection mode when the drift set changes from the previous issue's marker, and in
failure mode on failure, cancellation, or inconclusive ("Drift job"). The marker is set to this pass's value only after the detection notification is delivered, so
an undelivered notification is sent again in the next pass. Drift means the management account's reality diverged from Git, and
it is fixed by the same recipients as an apply failure.

`terraform-apply.yaml` triggers on push but has failure mode for the same reason as schedules — a failure after merge
is visible to no one and silently creates a state in which something merged is not applied. When the detection, order check, or layer check job fails,
the apply job ends as `skipped`, so it notifies on `failure` / `cancelled` of any check or apply job. The job the notification names
is the workload root's apply if it failed or was cancelled, otherwise the identity root's apply if it ran, and if neither ran,
the check job that did not succeed (the detection job is looked at first).
When an apply job ends in `success`, the per-apply-job `notify-success-<env>-<root>` notifies in success mode. The revert result is
sent separately by `notify-revert` in detection mode ("Reverting a failed apply"). `terraform-unlock.yaml`
has no notification — a human dispatches it and is watching the result on screen.

Secret scans (gitleaks / trufflehog / Trivy secret) and `zizmor` (high) fail the job on findings, so
<!-- github-code-security:replace-begin -->
failure mode already delivers them. `scorecard.yaml` has only failure mode — its findings are delivered as
code scanning alerts. `trivy-license` reports licenses that nobody has yet agreed are a problem, so
<!-- github-code-security:replace-with -->
<!-- = failure mode already delivers them. `scorecard.yaml` has only failure mode — its findings are delivered as -->
<!-- = an artifact. `trivy-license` reports licenses that nobody has yet agreed are a problem, so -->
<!-- github-code-security:replace-end -->
it is deliberately not wired.

## Go cooldown

Go has no equivalent of `min-release-age`. There is no means to make `go get` say "reject versions that are too new".
This inverts the relationship between tool and gate — pnpm rejects at resolution time, so the resolver is the gate, but
here **the check is the gate itself**, and if it only reports, the window exists nowhere.

`go-cooldown.yaml` gates on Pull Requests, and its targets are only the requires the change added or updated.
What is already in `go.mod` is left in place, and the window applies from now on — inherited state is not allowed to hold every branch
hostage. Only **direct** requires fail. Indirect versions are chosen by MVS and can be placed above the direct dependency's own lower bound.
A Pull Request cannot lower those, so failing them would produce a red with no remedy.

The window is **7 days** (`defaultWindowDays` in `scripts/toolchain/go-cooldown/main.go`). Go modules have no install script
— `go mod download` executes nothing — so the class of attacks in which a just-published version takes over the machine at install time
does not exist. What the window buys is the time until malicious code is built and shipped.

Emergency bypasses are held by [`go-cooldown-bypass.toml`](../go-cooldown-bypass.toml), and every entry has an expiry
([ADR-0702](../../docs/adr/0702-repository-operations-substrate.md) decision 18). Expiry arrives even when `go.mod`
does not change. **That is why the scheduled run is needed** — the bypass violations the Pull Request gate fails are limited to
entries applying to requires the change touched and entries the change adds or rewrites. This avoids failing every Pull Request on an expiry
caused only by the date advancing ([ADR-0603](../../docs/adr/0603-branch-protection-and-required-checks.md)
decision 11). Those are failed by the scheduled audit.

## AWS CLI signature

The AWS CLI distributor does not publish checksums, so the AWS CLI checksums in `mise.lock` are values mise computed
from the distribution when the lock was created. The distributor publishes PGP signatures for the Linux zip, so `aws-cli-signature.yaml`
confirms that those checksums are the values of a distribution whose signature was checked with the distributor's key (`scripts/toolchain/versions/awscli-team.hex`; the fingerprint is in the declaration of `scripts/toolchain/versions`)
([ADR-0503](../../docs/adr/0503-tool-execution-form.md) decision 2).

On Pull Requests it runs only for changes that touch the verification inputs (`mise.lock`, `mise.toml`, the key, the verification implementation and its dependencies, the trigger definition)
(`paths` in `checks.json`). When it runs, it passes without contacting the distributor only when the files changed in base...HEAD are
only `mise.toml` and `mise.lock` and the AWS CLI entry is the same as in base.
Everything else — including changes to the key or the verification implementation — checks both Linux distributions. base is the base SHA of the same event as the gate's change judgment, and the full history is fetched. If base cannot be read, it fails.
No check that fails merely because time passes is placed — expiry of the key fails only changes that alter the verification inputs and
`make mise-lock`, which recreates the lock ([ADR-0603](../../docs/adr/0603-branch-protection-and-required-checks.md)
decision 11). The macOS pkg is not checked, because the distributor publishes no signature for it.

## Runner containment

Every job in this directory starts, in its first step, `bullfrogsec/bullfrog` with `egress-policy: block`,
`dns-policy: allowed-domains-only`, `enable-sudo: false`, and its own `allowed-domains`.
Only when the first step (`id: harden-runner`, `continue-on-error: true`) fails does the second step (recovery)
prepare, and a third step with the same settings (`id: harden-runner-retry`) retries. If the third fails, the job fails.
This is because bullfrog does not retry fetching the agent or installing packages, and a transient distributor error would fail a required job.
Recovery does the following.

- Runs `apt-get update` with a cap. bullfrog runs `apt-get install` without `apt-get update`, so
  a package not in the index will never install no matter how many retries
- Adds, at top priority, an official mirror of another cloud that is not in the list to apt's source list (`/etc/apt/apt-mirrors.txt`).
  This prepares for an outage in which all mirrors in the runner's list fail to return .deb files (the runners on AWS on 2026-12-01). Fetched .deb files
  are verified by apt against the index hashes
- Checks, at widening intervals, whether the agent version bullfrog fetches can be fetched. Once it can, it proceeds to the retry. It neither writes nor
  executes what it fetched

The recovery step has `continue-on-error: true` and `timeout-minutes: 2`, and proceeds to the retry even if it fails or stops.
Whether the job fails is decided by the retry. The body's text and rationale are owned by `scripts/lib/harden`.
The retry succeeds only when the agent writes the readiness marker (`/var/run/bullfrog/agent-ready`). If the main step
fails after starting the agent, recovery sees that sudo is gone and ends without doing anything, and the retry can fail at installation after sudo was removed — it fails safe,
but loses the path of succeeding on the marker of a late-starting agent. Either way, the job never proceeds without network restriction
(confirmed in `action/src/main.ts` of v0.11.1. A Pull Request that bumps the version re-confirms it. ADR-0702 decision 23).

**A step with a status function (`always()`, `failure()`, `cancelled()`) has bullfrog's success at the head of its condition.**
A status function removes the implicit `success()`, so the step runs even in a job where both the main step and the retry failed, and then there is no
network restriction. The `if:` starts with this condition and `&&`, as in `(steps.harden-runner.outcome == 'success' || steps.harden-runner-retry.outcome == 'success') && always()`, and any `||` after it is wrapped in parentheses
(it binds weaker than `&&`, so it would bypass the leading condition). `make egress-check` requires this shape, and `make egress-apply` does not
rewrite it (humans write the expression). Status functions are written only inside the expression of a step's `if:` — appearing in a `- if:` opening, a quoted key,
flow style, or inside `run:` fails as an unreadable shape. YAML anchors and aliases are not used for the same reason. A job's `if:` decides another job, and that job's bullfrog protects it, so it is out of scope.
It checks outbound connections and name resolution against the list and rejects everything else — a compromised action or tool download
cannot exfiltrate to a destination the job has no use for. sudo is removed because in a job that keeps sudo, a step can remove the network restriction
itself. The decision and the accepted limits are owned by [ADR-0702](../../docs/adr/0702-repository-operations-substrate.md)
decisions 20-23.

This step is **placed inline in every job. This is a constraint, not a preference.**
A local composite action (`uses: ./.github/actions/*`) resolves only after the repository is checked out, and
bullfrog must run **before** checkout — checkout itself is an outbound call, and guarding it
is the purpose. Factoring it out opens the very window it was placed to close.

**What is not fixed is the source of the list.** [`.github/egress.toml`](../egress.toml) is the SSOT;
`make egress-apply` writes the first three steps of each job wholesale, copying the main step's `uses:`, and `make egress-check` fails on drift.
The same check rejects: a bullfrog step having keys other than `name` / `id` / `continue-on-error` / `if` / `uses` / `with`; the three steps not lined up
at the head of the job; the step between the main step and the retry not being character-for-character identical to the generated recovery step (`make egress-apply` rewrites an old-text recovery that has the generated `name:`); a job with steps having no bullfrog; and a job whose steps cannot be read (`steps:` starts at column 4, and a step
starts with a hyphen at column 6). The list of rejection conditions is owned by
the `egress/` row of [`scripts/README.md`](../../scripts/README.md).

**A job declares a capability class, not destinations.** What a job reaches is determined by *what it does*,
not by the job's own identity — execution descends from `make` to docker to `mise` inside the container, so
the needed destinations are not visible from YAML.

| Class | Destinations | Applies to |
| --- | --- | --- |
| `base` | GitHub API / web / codeload, `objects` / `raw` / `release-assets.githubusercontent.com`, `*.actions.githubusercontent.com`, and among the result and cache stores, the `productionresultssa<N>.blob.core.windows.net` numbers the bullfrog agent does not allow by default (how to add them is in the declaration's comments). IP `127.0.0.100` (the reason and the condition for removing it are in the declaration's comments. An IP passes without domain judgment, so the declaration's check rejects anything outside `127.0.0.0/8`) | **Applied implicitly to every job.** Not written in `classes` |
| `mise` | mise's own distributor and every backend `mise.toml` resolves — aqua / GitHub releases, the Go toolchain and module proxy, the node distributor, the npm registry (used by pnpm, which installs npm tools from the lockfile, and by tool-cooldown, which looks up publication times of `npm:` declarations), the Terraform Registry (added via `extra` by the tool-cooldown job that looks up provider publication times and lists), PyPI and python.org (added via `extra` by the tool-cooldown job that looks up publication times and lists for `pypi:` declarations and Python), and Sigstore (mise verifies artifact attestations) | Every job that installs tools. Gate, line verification, and source check jobs that install Go with `setup-go` and build the `scripts/` tools also declare this class |
| `go` | Where mise looks up the list of Go versions, the Go toolchain distributor, the module proxy (a subset of `mise`) | Jobs that install only Go, build the `scripts/` tools, and install no other tools (Checkov / KICS / Semgrep) |
| `terraform` | The Terraform Registry and provider distributors | Jobs that run Terraform (by [ADR-0205](../../docs/adr/0205-module-dependency-policy.md), no external modules are fetched) |
| `trivy` | The OCI distributors of the vulnerability DB and checks bundle | Jobs that run Trivy |
| `docker-hub` | Docker Hub's registry, auth, and layer distributors (R2 and S3 only for Docker Hub's Bucket hosts) | Jobs that run tools with upstream images (Checkov / KICS / Semgrep), and the job that builds the docker/tools image (Versions Check; the uv image and wheel distributors fetched by the `python_tools` stage are added via `extra`) |
| `deps-dev` | deps.dev (package supply-chain information) | Jobs that evaluate dependencies (Scorecard and others) |
| `aws-state` | STS and S3 endpoints (the reasons for the region and wildcard are in the declaration's comments) | Jobs that assume a role via OIDC and touch the state Bucket (the unlock job) |
| `aws` | `aws-state` plus IAM, KMS, and S3 Control endpoints | Jobs that call the AWS API with Terraform |
| `aws-notify` | `aws` plus SNS, EventBridge Scheduler, and Chatbot endpoints | Jobs that handle with Terraform a workload root holding notification components |
| `aws-governance` | `aws` plus GuardDuty, Inspector, Security Hub, and Macie (each region in the `default-regions` set) and CloudTrail endpoints | Jobs that handle with Terraform an identity root holding delegated administrator designations (the identity root's plan, apply, and lock-hold jobs) |
| `aws-cost` | `aws` plus Budgets and Cost Explorer endpoints | Jobs that handle with Terraform a workload root holding cost monitoring components |
| `aws-audit` | `aws` plus CloudWatch Logs and monitoring endpoints | Jobs that handle with Terraform a workload root holding the evidence vault |
| `aws-trail` | `aws` plus CloudWatch Logs, monitoring, CloudTrail, EventBridge, and SQS endpoints, and GuardDuty and Macie endpoints (each region in `used-regions`) | Jobs that handle with Terraform the workload root (security) holding the organization trail, the Log Group receiving it, the rule and dead-letter queue for GuardDuty finding notifications, the GuardDuty finding export destination, and Macie's organization settings and the security session |
| `aws-baseline` | `aws` plus IAM Access Analyzer, EC2, EMR, and SSM (each region in the `default-regions` set), the Config and ECR APIs (each region in `used-regions`), and Account endpoints | Jobs that handle with Terraform a workload root holding account and region safety settings (account-baseline) |
| `aws-bootstrap-close` | `aws` plus EC2 endpoints (each region in the `default-regions` set) | The member identity root's plan job (the bootstrap-closing stage reads the default VPC of each region in the set. [ADR-0604](../../docs/adr/0604-state-split-by-apply-role.md) decision 6) |
| `aws-ops` | `aws-state` plus KMS and SNS endpoints in the provider's region | The ops-migrate plan and apply jobs (they call the services of typed operations with the SDK) |
| `aws-ops-trail` | `aws-state` plus CloudTrail endpoints (each region in the `default-regions` set) | The ops-migrate verification (verify) job |

Anything specific to one job goes in that job's `extra` — scan data sources, the notification destination `hooks.slack.com`.
A destination that appears in a second job's `extra` is moved to a class.

**Classes are deliberately coarse.** Splitting them finely tightens the allowlist but increases classification decisions. **And a job placed in the wrong
class is exactly the failure this mechanism is meant to remove.** A class slightly wider than needed
still rejects everything outside it.

Destinations are written as domain names without ports. bullfrog does not filter by port, so the declaration's check
rejects destinations with ports. `*.example.com` does not include the apex. To add a destination, edit `.github/egress.toml` (into a class if it
derives from a capability, otherwise into the job's `extra`), run `make egress-apply`, and commit the generated
`with:`. Do not hand-edit the inline `with:` — `make egress-check` rejects it.

**The AWS destinations of jobs that run Terraform are reconciled against the Terraform configuration.** The declaration's `root` holds
the roots CI runs and the jobs that run them, and `type` holds the destinations called by resource / data source types.
`make egress-check` follows modules by relative path from each root to collect types, and fails on a type matching no `type`,
a job without the `type` destinations, and a job that allows `type` destinations but is named by no root.
The roots a job actually runs are read from the CI entry points `make ci-<kind>-*` the job calls (kind is a kind in the registry of `scripts/lib/cientry`),
from the call arguments in `.makefiles/terraform/operation/ci.mk` (placement is ADR-0604 decision 5), and it fails if they disagree with the `root` naming.
`type` destinations are required only of jobs that call an entry point of a kind that runs Terraform in that root (`Terraform` in the registry) —
a job that calls only entry points of kinds that do not run Terraform is not required to have them. The distinction is derived from the entry points called, so if the unlock job
also called an entry point of a kind that runs Terraform, that job would be required to have the type destinations. It fails if no job naming a root calls an entry point of a kind that
runs Terraform. A job that calls only entry points that do not touch a root (kinds targeting an env; the ops-migrate entry points) need not be named by `root` even if it allows `type` destinations — it does not run Terraform, and AWS is called with the SDK by the entry point's tool. It fails if the region set of a
`type` destination that contains a region does not match the set of regions where blocks of types matching that `type` are placed (the literal of the block's `region`
argument; for blocks without one, the single `region` of the aws provider followed), and also
if a block's `region` argument (for `action`, inside `config`) is not a region-shaped literal, or if an `action`'s `region` is in an
unreadable shape (`region` outside `config`, two or more `config`, a dynamic `config`). Only `region = each.key` is
read as each region of the set obtained by resolving the block's `for_each` in the context of the module call, and it fails on unresolvable shapes, empty sets, or elements
that are not region-shaped (the resolvable shapes are in the `egress/` row of `scripts/README.md`). Destinations for a region set are written with the declaration's `region_set` set and
`{<set>}` in the destination (`regions = ["us-east-1", ...]` of `[region_set.<name>]`, and the destination `"ec2.{<name>}.amazonaws.com"`.
A destination has one `{}`, and a set no destination uses fails). Roots under `usecases/*/reference` are also followed, and it fails if a block's `region` cannot be resolved (no destinations are required).
Destinations of global services whose region AWS fixes are excluded from reconciliation by a closed list in `scripts/toolchain/egress`. It also fails if an entry point name appears outside jobs (such as an `env:` before `jobs:`).
A change that adds a new AWS service type includes that `type` and the addition of destinations to the class in the same change.
A change that adds a job that runs Terraform includes that root's `root` declaration in the same change. A prefix `type` is limited to the range where
every matching type can be said to call the same destinations — types that call a different endpoint under the same service name
(such as S3 directory buckets) are declared separately by type name. When a destination is missing, the Provider keeps retrying the blocked call, and
the job times out without stating a reason — some APIs are first called at apply even when plan passes, so plan
success does not reveal this gap. Calls that do not go through types, such as the backend or credential exchange, jobs that run terraform without going through
a `ci.mk` entry point, and entry point calls that do not appear in workflow lines (such as inside a composite action) are
outside this reconciliation.

When removing a resource, remove the destination allowance in two stages. The deletion apply also calls that type's destinations to re-read and delete the resource remaining in the state
(an inference from Terraform's deletion behavior; no run has confirmed it).

1. Remove the module call and any `type` (and its destinations) that no root uses anymore. Even for a `type` still in use, remove from the `type` declaration the destinations of regions
   no root calls anymore. Do not remove the job's class or `extra` — what `egress-check` requires to be removed in
   the same change is the `type` declaration and its destinations, not the job's allowance.
2. Promote that change to each deploy branch that applies the root, and confirm that the deletion apply succeeded for that root in each env.
3. In a later change, remove the class and `extra` no longer used from the job. When another job still uses the class, remove from that
   class's `hosts` only the destinations that no job using it needs anymore.

Putting 1 and 3 in the same change, or promoting 3 before 2, is expected to block the deletion apply's destinations and make it time out without stating a reason
(no run has confirmed it). Blocked destinations appear, as above, in bullfrog's verdict table. The fix is to restore the removed class or
`extra` and apply again.

Promotion admission (ADR-0603 decisions 46-48) expands, from the tree at the tip of the target deploy branch at judgment time, the destinations each root of that env needs.
If the job in the head tree that runs that root's Terraform does not pass any of those destinations, `make promotion-egress-gate` of
`deploy-source-check-<env>` fails. The needed destinations are expanded from the tip tree's `type`, `region_set`, and HCL, so a promotion that removes the last
allowance of a destination for a type still present in the tip tree, in the same change as the module, fails (it passes if another class or `extra` keeps the same destination).

When the success of that root's apply job cannot be confirmed in the apply for the push to the tip (failure, cancellation, skip, in progress), only a head that does not reduce
the domains of destinations allowed by the jobs running that root in the tip tree passes. Promoting 3 after 2 failed
fails here even though the type is already gone from the tip tree. Fixes for the failure and reverts are promoted while keeping the job's allowance.
The only evidence of success is the apply job of the target env's own root; prd's predecessor success (decision 43) and admin's recovery approval (decision 41)
do not substitute for it. When there is no apply run, there are two or more, the responses or trees cannot be fully read, or there are zero targets, admission does not succeed.

After the judgment, admission reads the open Pull Requests with the target as base (including drafts), and passes only when there is exactly the one target Pull Request and its head is the judged
head. It then re-reads the apply evidence and the tip. While two or more Pull Requests are open for the same target, none passes
(ADR-0603 decision 46). Decide which one to keep, close the others, then close and reopen that one to re-take admission and plan. There is no redo just before
merge. Admission looks at the tip and head trees at admission time and the apply job's conclusion, and does not see reruns of apply after admission or that
deletion finished in real AWS (ADR-0603's guarantee scope). Admission records the tip, the apply run and attempt, the per-root evidence state and the conditions imposed,
and the number of open Pull Requests in step outputs and the job summary. What runs is the base commit's code, and the head tree is opened as data, so
a change that alters the writing or meaning of `.github/egress.toml`, the shape of workflow jobs, or the shape of `ci.mk` entry points first promotes the reader
to each deploy branch before using it.

Blocked destinations appear in the per-connection verdict table that bullfrog writes to the run's job summary. That is where to read
when a failure whose reason is not visible from the job log is hit, and the fix is to widen the class or `extra`,
not to drop to `audit`.

## Runner version

The labels named by `runs-on:` have [`.github/runners-pin.toml`](../runners-pin.toml) as SSOT;
`make pin-runners-apply` writes them into each workflow, and `make pin-runners-check` fails on drift.
Do not hand-edit labels — the check rejects it.

**What is pinned and what is not is owned by [ADR-0505](../../docs/adr/0505-ci-runner-label-pinning.md).**
What stops is only the OS version being swapped; image updates under the same label do not stop.

## Shared composite actions

Reusable composite actions are placed in [`.github/actions/`](../actions/).

| action | Role |
| --- | --- |
| `setup-mise` | Installs the pinned mise after verifying its digest, then installs the tools the caller names |
| `go-modules` | Restores the Go module cache keyed on `scripts/go.sum`, downloads with retries and verifies, and saves only on a miss |
| `upsert-pr-comment` | Upserts a PR comment by marker (detect existing → update / create). `status: success` updates an existing one but does not create a new one |
| `notify-detail` | Trims a scan's Markdown summary down to the finding rows only, so detection notifications can name findings without carrying prose meant for PR comments |
| `upsert-report-issue` | Writes a periodic report to a single issue using the title as the identity key. The caller chooses `open` (create / update), `close`, or `keep` (do nothing) |

### mise installation

Workflows that need mise use [`setup-mise`](../actions/setup-mise/action.yaml). The action downloads the pinned
mise binary to a file with retries, caches it by version and digest, and verifies the SHA256 every time before execution.
**It does not trust the cache merely because it was restored** — a mismatch is discarded and re-fetched, and a second
mismatch fails the job.

Tool versions stay in [`mise.toml`](../../mise.toml). The caller passes only the specification of the tools it needs.
The action installs tools with `MISE_LOCKED` only from the sources and checksums in [`mise.lock`](../../mise.lock), and does not query
the GitHub API for versions or sources — querying would make the CI of concurrent Pull Requests share the `GITHUB_TOKEN` API limit, and jobs that hit
the limit fail (ADR-0503 decision 2). Tools not in the lock and versions differing from the declaration fail without being installed.
When changing a version, rewrite the lock with `make mise-lock`. Drift between the lock and the declaration is failed by `make versions-check`.
`make actions-mise-pin-lint` rejects a mismatch among the action's version, digest, and cache key. To update mise
itself, raise `min_version` in `mise.toml` and run `make pin-mise-resolve` — it writes the version and checksums into the action and
`docker/tools/Dockerfile`, and drift from the declaration is failed by `make pin-mise-check`.
`make tool-cooldown-gate` applies a 14-day window to the Release publication time of `github:jdx/mise` for the raised version.

In `tools`, list the tools launched by the make entry points the job runs, before the make step. When adding a new tool launch to a recipe or a Go tool,
also add it to the `tools` of the jobs that run it. Omissions are failed at Pull Request time by `make job-tools-lint` (a prerequisite of `actions-lint`).
The mapping of names to suppliers and the exclusions for over-approximation are owned by [`job-tools.json`](../job-tools.json)
(the `job-tools-lint/` row of [`scripts/README.md`](../../scripts/README.md)).

### Go module fetch

Jobs that build the Go tools in `scripts/` go through [`go-modules`](../actions/go-modules/action.yaml) before make.
Jobs that install Go with mise have `setup-mise` call it when `tools` contains `go` as a word, so it is not written in the
workflow. Jobs that use `actions/setup-go` call it right after with `cache: "false"` — setup-go owns the cache.

The action proceeds in the following order.

1. Restores the module cache keyed on the hash of `scripts/go.sum`. It has no `restore-keys` — Go does not delete
   modules, so restoring from a nearby key and saving would bloat the cache every time `go.sum` changes
2. Tries `GOWORK=off go -C scripts mod download` up to 4 times with intervals, and fails the job if all fail. This absorbs transient errors from proxy.golang.org,
   and download also checks modules already in the cache against `go.sum`
3. With `GOWORK=off go -C scripts mod verify`, checks that the cache's zips and extracted files have not been rewritten since download.
   verify does not read `go.sum`, so the chain closes only after 2
4. Saves only on a cache miss. Saving happens before make, so content after the job's code touched it is not saved

Jobs that check out the base commit (`deploy-source-check-<env>` of `deploy-gate-<env>.yaml` and the judgment
jobs) cannot assume the action exists in that tree. Only these jobs hold the same retry as 2 in an inline `run:`.
That the env names, values, and body are the same as the action's is checked. The check that limits the `run:` of the source check job and the judgment job to a closed
set also accepts this step only when it is exactly the same (`scripts/lib/gomodules`). `make go-modules-lint` checks the action's order and
content, the call from `setup-mise`, the call in jobs that use `actions/setup-go`, and the shape of this exception.

### Cache safety

Caches are per branch — a run restores only its own ref's and the default branch's —
so a Pull Request run cannot write a cache that a later `release/*` push restores.
That is why caching stays enabled in normal CI.

Poisoning becomes possible **when untrusted PR code runs in a trusted scope and a cache is
saved during that time**. `pull_request_target` and `workflow_run` run in the base ref's scope, so a workflow that checks out
the PR head there leaves a cache where privileged runs read it. Do not combine these two.
Workflows that handle untrusted code turn caching off.

A restored cache is used only after being matched against fixed values (ADR-0103 decision 11). The mise binary is matched by digest, and Go
modules by `go.sum` ([Go module fetch](#go-module-fetch)).

### PR comment fences

**A fence around text whose content an attacker can influence takes its length from that text. It is not fixed.**
`upsert-pr-comment` computes a fence one longer than the longest run of backticks in the body, but only on the path where
`details-summary` is passed. Without that input, the body passes through untouched — some callers
write Markdown meant to render (headings, tables, their own `<details>`).

A caller that fences part of the body itself on the pass-through path owns that fence. A fixed
triple backtick can be closed by any body that reproduces source lines — a linter quoting a file written by the Pull Request author
drops a triple backtick into the block, and everything after it renders as live Markdown under the bot's name.

**The same rule applies to inline code spans**, because they are merely fences of length 1. Where
paths matter, the only bytes a path cannot hold are NUL and `/`, so backticks, `@`, and link syntax are all
usable. Callers do not place repository-derived paths in spans or in bare Markdown; they fence the whole list with a length taken
from the list itself.

Callers must also keep the body under the action's `max-length`. **This is applied before
the fence is added** — a body cut there loses its closing fence.

`make pr-comment-fence-lint` checks the mechanically decidable part, but it cannot decide whether a body is attacker-derived.
**The rule is broader than the linter.**

## Notes

- **Do not pass secrets to jobs that comment on PRs.** Secret masking covers only the path by which the runner takes job output
  into the log. Bytes a step writes to a file with `tee` do not go through it, and
  `upsert-pr-comment` reads the body from exactly that file. A value that looked masked in the log lands raw in the published
  comment. `make pr-comment-secret-lint` fails when anything other than `GITHUB_TOKEN` is passed to a job that uses this action,
  or to a job whose artifact such a job downloads by `artifact-ids`.
  The check reads only direct `secrets` references, so it can be bypassed via
  `needs.<job>.outputs` — **what holds is the rule, not the linter.**
- **`upsert-pr-comment` matches its own comments by the bot author and the leading marker.** In a public repository
  anyone can post a comment with the marker, and all workflows here comment as the same bot, so
  neither the marker nor the author alone identifies a comment. A body the action wrote always starts with the marker,
  and a planted one does not. `github-token` must be a token that posts as the bot —
  a PAT posts as a user, and the action never finds those comments and leaves a new comment every time.
- **An expression interpolated into a `run:` body is code, and only zizmor looks at it.** `${{ }}` is
  substituted before the shell interprets anything, so an unquoted `github.event.*` ends the command and
  starts the attacker's. shellcheck-family gates are structurally blind to this (the reason is in the
  `actions-shellcheck` row of [`scripts/README.md`](../../scripts/README.md)). Bind expressions into `env:` and
  read them in the shell as `"$VAR"` — the value arrives there as data.
- Exceptions to zizmor audits are placed in `.github/zizmor.yml`. `ignore` is per file, and a **new** workflow that hits
  the same audit fails. Entries are not kept as a permanent allowlist; they are removed as soon as the original finding is fixed
  ([ADR-0501](../../docs/adr/0501-development-tooling-composition.md) decision 13).
- **GitHub automatically disables scheduled workflows with no commits for 60 days, and does so silently.**
  Keeping them alive is outside this template's scope — no keepalive job is provided. Expect to re-enable a repository
  that has gone quiet from the Actions tab.
- A repository created from the template starts with every workflow in the `disabled_fork` state, and nothing
  runs. `make setup-workflows-enable` enumerates and enables them. It is idempotent and may be rerun.
- `trivy-fs.yaml` does not fail its check. Findings are written to a PR comment regardless of whether a fixed version exists,
  and the stopping judgment is owned by the release promotion gate. **Neither does promotion silently ship known vulnerabilities,
  findings are also sent to code scanning. <!-- github-code-security:line -->
  nor is a normal Pull Request held hostage by vulnerabilities it did not bring in.**
- `govulncheck.yaml` does not fail its check either.
