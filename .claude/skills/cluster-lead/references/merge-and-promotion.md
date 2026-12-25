# The merge queue and promotion (lead)

Details for `/cluster-lead` §4 and §5. The rules of merge and promotion themselves (never merge a PR whose verification
failed; match against the promotion's expectations) are owned by `AGENTS.md` *Git conventions* and ADR-0601 decision
10, and the procedure for merging a promotion PR is owned by the `apply の job` (apply job) section of `.github/workflows/README.md`.
This file holds the procedure for when the lead runs several PRs through together.

**Call make targets as `make ai-<target>`** (`AGENTS.md` *Commands to use*). The ai- form prints nothing on success,
so read findings, counts, the final verdict line and printed commands from `tmp/ai-logs/<target>.txt`. Call targets
whose output is itself the value (`make base-branch` and the like) bare.

The lead may keep helper scripts that automate this procedure outside the repository (under `tmp/` in its own
worktree, for example). Even when relying on a script, do not drop the checks below.

## 1. Checks before putting `merge 可` in the queue

Do not queue on the strength of the worker's report. Re-read.

```sh
gh pr view <PR> --json headRefOid,headRefName,mergeStateStatus,baseRefName,body,closingIssuesReferences,isDraft,mergeable
gh pr checks <PR> --json name,state,link
```

- **The head SHA matches the report.** If it differs, the worker pushed afterwards. Have it report again with the new
  head.
- **The base is the live release line** (`make base-branch`). If it is not, do not queue the PR. A PR left on the old line
  right after the next line was cut is retargeted by §4; raise any other base to the owner. Promotion PRs follow §3, not
  this item.
- **Read CI from a freshly fetched list.** How to count green (including handling cancelled sibling runs) is owned by
  `/cluster-worker` §3.
- **The declared required checks reported on that PR.** If the PR's base is old, checks added since then have not run.
  Match the check names in `.github/settings/checks.json` on the current line against the PR's check names. Separate
  those skipped because the path did not select them from those that do not exist. If any are missing, have the worker
  take in the release line.
- **Closing and reopening a PR can leave the merge ref on the old base** (`gh run rerun --failed` also uses the same
  SHA). If you are counting on a fix on the base side, have the worker push a new head that takes it in, and confirm it
  from the checkout line in the job log (`Merge <head> into <current-line-head>`). Use reopening only to start CI on a
  head that has no run.
- **Review records.** The body has the impl and test review records (scope, model, handling of findings) separately.
  For test, `対象なし` is enough only when the diff has no test changes. A skip on a change that is not small needs the owner's
  answer in the section. Accept a skipped one only in the form of the `省略と見積もり` (skipped, with estimate) section (`/cluster-worker` §5). Commits added
  after the last review (CI fixes and conflict resolutions included) have been reviewed. If a take-in or conflict
  resolution added a fix that changes the meaning of functionality or tests, have just that fix reviewed before merge.
  Without records, do not queue it. Send a merged PR with no records to post-hoc review.
- **Read the bot comments on the PR.** Trivy and other tools sometimes put findings only in comments, not in checks
  (`.github/workflows/trivy-fs.yaml`).
- **Public wording** (`/cluster-worker` §7). The wording for where a decision came from
  (`.claude/skills/cluster-lead/references/decisions-and-owner.md` §2).
- **Avoid misreading the state.**
  - A worker's PR is a draft until the merge. Read `isDraft` to tell; a draft can report CLEAN. Do not return a PR only
    because it is a draft. Judge a draft by its checks and conflicts, and read the state again after turning it ready
    (§2.3).
  - On a promotion PR to admin, BLOCKED right after turning a draft ready usually means the required checks that rerun on
    ready are running. Wait for them to finish. Do not ask for code owner approval.
  - A Dependabot PR does not become CLEAN without code owner approval. Ask the owner to approve after the checks pass.
    The lead does not approve in the owner's place. When a worker pushes to a Dependabot PR, the owner's approval is
    dismissed.
  - Right after a push, `mergeStateStatus` can return UNKNOWN. Wait a moment and read it again.

## 2. Running the queue

### 2.1 Is a promotion running?

A promotion merge is pinned to the confirmed head. Merging into the line in the middle of a promotion moves the head,
stops the running promotion, and forces it to be reopened. **Before merging, see whether a promotion is running.** If
one is, only receive the `merge 可` reports and line them up, and wait for the promotion to end. There are two things to
look at; if either is present, a promotion is in progress.

```sh
gh pr list --base <デプロイブランチ> --state open --json number,headRefOid   # デプロイブランチごとに
gh run list --workflow terraform-apply-<env>.yaml --limit 5 --json status,createdAt   # admin は terraform-apply.yaml。completed でないものを見る
```

If the lead runs promotions with its own helper, also see whether that mechanism is running.

### 2.2 Run on a stacked tree

Re-taking-in one PR at a time and waiting for CI piles up one CI wait per PR, serially. Instead, stack the queued PRs
locally and find what breaks in combination before merging.

1. From the head of the live release line, make a throwaway tree (a detached worktree under the lead's worktree, or a
   copy from `git archive`). Never push from this tree.
2. Merge the heads of the queued PRs in order. Take a PR that conflicts out of the queue and ask its worker to take in
   the line. **Whenever a PR leaves the queue, for whatever reason, take out the PRs whose body
   says they come after it, and rebuild the stacked tree from the rest** — the checks can pass on a dependent PR alone, so
   they do not catch a wrong order.
3. On the stacked tree, run the generated-output and declaration checks.

   ```sh
   make ai-makefiles-readme-check ai-agent-rules-check ai-egress-check ai-skill-lint ai-versions-check RUNNER_MODE=host
   ```

   The ai- form prints the log location only on failure. To read findings, read the logs under `tmp/ai-logs/`.
4. Check promotion-intake compatibility (ADR-0603 decision 50) on the stacked tree too. A green `promotion-compat` per
   PR is the verdict for that PR going in on its own. GitHub's `pull/<N>/merge` can stay on an old base, so do not use
   it as the tree to check. `make promotion-compat-check` is the CI entry point, but it also runs locally if you pass
   the inputs as environment variables (the canonical description of the inputs is in
   `scripts/release/promotion-compat/main.go`). It reads the head of each deployment branch from
   `refs/remotes/origin/<branch>` and does not fetch on its own, so fetch first.

   ```sh
   git fetch origin <各デプロイブランチ>
   BASE_SHA=<線の先頭の SHA> MERGE_SHA=<重ねた木の最後の merge の SHA> make ai-promotion-compat-check RUNNER_MODE=host
   ```

   It builds the scripts at the head of each deployment branch, so it is heavy. Count it against the limit of one at a
   time per window.
5. **Read the verdict from the exit code.** Write the output to a file, look at rc, then proceed to merge. The form
   `check | tail -2 && merge` looks at tail's exit code when pipefail is off, so the merge runs even when the check
   fails.

### 2.3 Merge one after another

- Merge one after another without re-taking-in. The release line is not strict. Wait for PRs whose CI has not
  finished; skip PRs that fail or conflict, and return them to the worker. A conflict is
  `mergeable` CONFLICTING. For a draft, judge CLEAN or UNSTABLE only after turning it ready (below); a PR that is then
  neither is skipped and returned too.
  However, for a PR that is BLOCKED only by rows of a cancelled sibling run, the lead reruns that run
  (`/cluster-worker` §3).
- **Re-read the PR right before merging it, then pin the merge to the checked head.** `--match-head-commit` pins only the
  head; it does not stop a base that was switched after the check. The only merge method the ruleset allows is merge
  (`.github/settings/rulesets/common.json`).

  ```sh
  gh pr view <PR> --json headRefOid,headRefName,baseRefName,isDraft
  ```

  Compare the head, the head branch name and the base with those from §1. Only when all three match, turn the draft ready
  (skip this for a PR that is not a draft) and read the state again.

  ```sh
  gh pr ready <PR>
  gh pr view <PR> --json headRefOid,mergeStateStatus
  ```

  When it is CLEAN or UNSTABLE, run the merge as a separate command.

  ```sh
  gh pr merge <PR> --merge --match-head-commit <照らした SHA>
  ```

  - If the base or the head branch name differs from what you checked, go back to §1, even when the new base is another
    `release/*`. The stacked tree was built on the old base.
  - If `headRefOid` moved, have the worker report again with the new head.
  - If the PR does not merge after it was turned ready, turn it back into a draft (`gh pr ready <PR> --undo`) before
    returning it to the worker.
- **Do not add `ready_for_review` to the triggers of the checks for PRs to the release line.** Turning a draft ready right
  before the merge would start every check again and hold the merge until they finish. Only the admin promotion gate
  (`.github/workflows/deploy-gate-admin.yaml`) reads the draft state.
- **PRs that delete neighbouring lines of the same declaration always conflict with each other.** Do not put them in one
  batch. Merge one, have the worker of the next one take in the line, then merge that one.
- For a PR that went DIRTY by conflicting with a PR merged before it, ask the worker to take in the line, and put it in
  the next batch.
- Put a PR skipped by a transient GitHub GraphQL failure back into the next batch.
- Place a PR that presupposes another PR's merge later, following the order in its body. When a new decision removes
  the reason for the ordering constraint, review the order.

## 3. Promotion

### 3.1 Approval

- The owner is the approver of promotions. Only within the range the owner delegated to the lead by standing answer
  does the lead open and merge. While the owner is away, only the envs approved before stepping away
  (`/cluster-lead` §8).
- Unexpected changes (including destroy) and irreversible changes are stopped and raised to the owner before merge
  even when delegated (ADR-0601 decision 10).

### 3.2 Batching

- Finish each merge as it arrives (so following workers can cut from the new line), and batch promotion into one run at
  a break.
- Pin the commit to promote only after that commit's line verification (`line-gate`) succeeds (`docs/setup/release.md`).
- The expectation (plan lines) is the sum, per root, of the plan job lines of each PR in the batch. When the sum does
  not hold, such as two PRs touching the same resource, stop that env and confirm. The expected numbers add up plans of
  PRs on old bases, so they tend to be inflated. An actual plan that is smaller is not by itself a reason to stop. Stop
  when a destroy or an unexpected resource appears.
- Separate changes that must be applied in a set order from ordinary batches, and run them through an ordered
  promotion.
- For a change that adds a declaration shape the intake reads (ADR-0603 decision 52), promote the intake code change to
  every env first, then merge the PR that adds the declaration.

### 3.3 Opening and merging

Run promotions to deployment branches that have an env in parallel (each env applies to a separate account, so there
is no reason for them to wait on each other). For each env, do the following.

1. Open the promotion PR (an example is in step 5 of `docs/setup/bootstrap.md`). Write the expectation (plan lines and
   the resources that change) in the body.

   ```sh
   gh pr create --base <デプロイブランチ> --head <リリース線> --fill
   ```

2. Check that the required checks turn green, and that the plan lines and the list of changing resources match the
   expectation.
3. Additional checks per destination: for prd, `make ai-promotion-order-check PR=<number> HEAD=<SHA>` (ADR-0603 decision
   43; proceed only when the last line is `promotion-order: verdict accept`); for admin,
   `make ai-promotion-lock-merge-check PR=<number> HEAD=<SHA>` (ADR-0603 decisions 40-42; proceed only on 0). When called
   through ai-, read the verdict line from the log under `tmp/ai-logs/`.
4. After `git fetch origin`, run `make ai-promotion-source-check PR=<number> HEAD=<SHA>`. Proceed only on 0, and merge
   with **the merge command it prints last** (`gh pr merge <number> --repo <owner/name> --merge --match-head-commit <SHA>`).
   When called through ai-, read that command from `tmp/ai-logs/promotion-source-check.txt`.
5. After the merge, run `git fetch origin`, then `make ai-promotion-reporter-check PR=<number> HEAD=<SHA>`. If it fails,
   stop the next promotion.
6. Watch apply progress in the run of the destination env's apply workflow.

   ```sh
   gh run list --workflow terraform-apply-<env>.yaml --branch <デプロイブランチ> --event push --limit 3
   ```

   For admin it is `terraform-apply.yaml`. Read the verdict from the run's conclusion and the jobs' conclusions.

### 3.4 When it stops

- **Stop and consult only for the env that differs from the expectation.** Do not stop the other envs.
- If a merge into the line in the middle of a promotion moves the head, close the old promotion PR that is still open
  and then reopen it (an open PR left for the same destination fails the intake — ADR-0603 decision 46).
- For a transient failure in the middle of a promotion, run `gh run rerun --failed`, then move only that env forward
  again.
- Sometimes only the CI role can read the full text of an apply failure. Look for the cause in CloudTrail deny events
  (the lead pulls them read-only, or it is an owner's step if the read needs permissions). AccessDenied a few seconds
  after a permission update is propagation delay, and rerunning the failed job passes. If the rerun also fails, the
  permission is missing.
- Agents do not start the approval for recovery after an admin apply failure (a workflow the owner starts). Ask the
  owner with a single command.
- A change that uses a declared permission (removed, forget and the like) can make the permission disagree with state
  right after apply, and even fail the plan of unrelated PRs. Have a small PR that only removes the permission prepared
  in advance, and merge it at the same time the promotion ends.

## 4. Tags and lines

- **After merging the release notes PR, merge no other PR until the tag is cut.** Changes not in the notes would get
  into the version. If one got in, insert a PR that adds to the notes.
- Cut the tag with `make tag-patch`, `make tag-minor`, `make tag-major` or `make tag-version`; passing `NEXT=` also cuts
  the next line. The canonical procedure is `docs/setup/release.md`. When the owner cuts it, have the owner first align
  the local tree with the origin line.
- **After cutting the tag, cut the next line without delay.** Do not merge into the release line until the line exists.
  Before cutting the line, promote the old line's unpromoted merges all the way to production.
- Once the line exists, retarget open PRs with `gh pr edit <PR> --base <new-line>`, and ask the workers to take in the
  new line and run CI (including `promotion-compat`). Changing the target alone leaves the merge ref on the old base.
- If the lead's helper scripts hard-code the line name, fix them after cutting the line.
- **Question date constraints.** Separate operations that truly need a date (an irreversible reservation, for example)
  from operations that were merely put on it. Do not tie version tags to dates.

## 5. After the merge

- **The lead closes issues** (the `/impl-issue` Step 9 row of `/cluster-bootstrap` §2). Closing keywords work only when
  the base is the default branch. After the merge, read the issue's state; if the verdict in the `merge 可` report is
  complete and the issue is still open, close it as completed and comment with the grounds. If the verdict is partial
  or on hold, do not close it. The worker who was told of the merge writes the hand-off comment.
- If an umbrella issue, or an issue with follow-up work left, was closed by `Fix: #N` in a title or `Closes #N` in a
  commit body, reopen it and comment.
- Check the signal ledger, and answer the worker who handed the PR over with `merge 済` as soon as it is merged: the worker
  stamps the merge time on that answer. Tell it the result of a promotion separately.
- Take stock of newly filed issues and sort them (`/cluster-lead` §2.2).

## 6. Waiting mechanisms

Pitfalls when waiting for a merge or promotion to end with a background command. Shell quirks themselves are owned by
`.claude/skills/cluster-worker/references/checks.md` §8.

- **Keep waits in one serial chain.** Do not tie a wait to an argument of another wait's command line. When reordering,
  stop all the later waits first, then start them again. Before stopping one, confirm with `gh pr view --json state`
  that it has not already merged.
- Do not write the name you match with `pgrep -f` in the wait's command line itself. It matches itself and keeps
  waiting with the condition never satisfied. Put the name to match only inside the script file, and look at the PR's
  state with `gh pr view --json state`.
- Do not use `&` inside a background Bash. The mechanism is detached, and the completion notice never comes.
- Stop a mechanism that waits for CI on the head SHA. When a push moves the head, rebuild it on the new head.

## 7. Environment

- When you temporarily change repository settings or an environment, diff the actual required contexts against the
  declaration right after the work and before the next merge, and confirm the count and the names. Never place
  credentials that bypass protection in CI or in local helpers.
- When local docker networks pile up (`all predefined address pools have been fully subnetted`), the pre-push secret
  scan fails. Have the workers delete the compose networks during cleanup, and prune only after the owner's approval.
- When a PR that upgrades tool versions enters the line, the lead sets up the host tools. Workers neither install nor
  uninstall.
