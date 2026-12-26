# Promotion, tags and lines (lead)

The part of the merge work that is specific to this repository: `/cluster-lead` §5. The rules of promotion themselves (match
against the promotion's expectations) are owned by `AGENTS.md` *Git conventions* and ADR-0601 decision 10, and the procedure
for merging a promotion PR is owned by the `apply の job` (apply job) section of `.github/workflows/README.md`. How to call make
targets is in `local.md` *Checks and load* (`local.md` is `.claude/skills/cluster-bootstrap/references/local.md`).

## 1. Is a promotion running?

A promotion merge is pinned to the confirmed head. Merging into the line in the middle of a promotion moves the head,
stops the running promotion, and forces it to be reopened. **Before merging, see whether a promotion is running.** If
one is, only receive the `merge 可` reports and line them up, and wait for the promotion to end. There are two things to
look at; if either is present, a promotion is in progress.

```sh
gh pr list --base <デプロイブランチ> --state open --json number,headRefOid   # デプロイブランチごとに
gh run list --workflow terraform-apply-<env>.yaml --limit 5 --json status,createdAt   # admin は terraform-apply.yaml。completed でないものを見る
```

If the lead runs promotions with its own helper, also see whether that mechanism is running.

## 2. Approval

- **The owner is the approver of promotions.** Only within the range the owner delegated to the lead by standing answer
  (the promotion row of `local.md` *Rows added to the standing answers*; by default it stays with the owner) does the lead
  open and merge. Unexpected changes (including destroy) and irreversible changes are stopped and raised to the owner
  before merge even when delegated (ADR-0601 decision 10).
- While the owner is away, only the envs approved before stepping away (`/cluster-lead` §8).

## 3. Batching

- **Finish each merge as it arrives (so following workers can cut from the new line), and batch promotion into one run at a break.** A break is when the PRs you want
  in are all there, before the owner steps away, or when a PR that produces a diff has gone in. Waiting accumulates as
  count × cost per run × serial.
- Pin the commit to promote only after that commit's line verification (`line-gate`) succeeds (`docs/setup/release.md`).
- The expectation (plan lines) is the sum, per root, of the plan job lines of each PR in the batch. When the sum does
  not hold, such as two PRs touching the same resource, stop that env and confirm. The expected numbers add up plans of
  PRs on old bases, so they tend to be inflated. An actual plan that is smaller is not by itself a reason to stop. Stop
  when a destroy or an unexpected resource appears.
- Separate changes that must be applied in a set order from ordinary batches, and run them through an ordered
  promotion.
- For a change that adds a declaration shape the intake reads (ADR-0603 decision 52), promote the intake code change to
  every env first, then merge the PR that adds the declaration. Do not mix it into a batch.

## 4. Opening and merging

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

## 5. When it stops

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

## 6. Tags and lines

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

## 7. Reading the state of a promotion PR

- On a promotion PR to admin, BLOCKED right after turning a draft ready usually means the required checks that rerun on
  ready are running. Wait for them to finish. Do not ask for code owner approval.
- Only the admin promotion gate (`.github/workflows/deploy-gate-admin.yaml`) reads the draft state.
