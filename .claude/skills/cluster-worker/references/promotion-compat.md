# Changes that touch the promotion admission (worker)

The rules for the promotion admission (ADR-0603 decisions 40-52), the admission compatibility check (decision 50), and
the two-stage order (decision 52) are owned by ADR-0603. What is written here is what a worker opening a PR checks in
advance.

## 1. Why care is needed

- The promotion admission (`promotion-egress-gate`, `promotion-order-gate`, `promotion-lock-gate`, and the
  `scripts/lib/cientry` and `scripts/lib/egressdecl` they use) **runs with the old code on the deployment branch side
  (base).** This is by design, so that the admission cannot be rewritten by code on the PR side. Therefore, even when the
  PR's CI (the head code) is green, it can fail for the first time at promotion.
- `promotion-compat` is required on PRs entering a line (decision 50). Confirm in the PR's run that the row for each
  deployment branch that has an env is ok.

## 2. Check before opening the PR

- See whether the diff touches files the admission reads (`.github/egress.toml`, workflows, ci.mk, the env identity
  roots, CODEOWNERS, the promotion-lock declaration, and others).
- If it does, confirm **whether it adds a new kind to the shapes the admission reads** by whether the declaration values
  the diff touches already exist on the base (for example: the classes of a new egress job are only base class names and
  an empty list; the make entry points a workflow calls all already exist; the admission already handles a new
  environment name). List those grounds in the `merge 可` report.
- A change to `ops/` only does not need to be split into two stages, because the admission tools do not read it. Write
  "受付が読むファイルを触っていない" in the report.
- A change that only adds egress destinations (adding a class) does not stop the admission. What the admission checks is
  "does it let the needed destinations through" and "does it not reduce destinations".

## 3. Splitting into two stages (decision 52)

Put in a change that adds a shape the admission reads in the following order.

1. First open a PR that adds only the admission code (the registry), and promote it to all envs.
2. After that, open the main PR that adds the declaration shape.

Examples of shapes this covers: a new kind of entry point in ci.mk, a target in ci.mk that is not an entry point, and
names of workflows, jobs, artifacts, run-names and output keys that the admission looks for.

- Between the two stages, a test rejects the state where something is in the registry but has no entry point. Exclude
  it by name in the test, and attach a watch that fails when the excluded kind appears in the real file. The main PR
  removes the exclusion.
- Do not mix this kind of PR with ordinary PRs in the lead's batch (write that in the report to the lead).

## 4. When changing the admission code

- When you add permissions to an admission job, fix in the same PR the permissions table of `scripts/lib/egressgate`,
  the fixtures of required-check-lint and promotion-egress, and each deployment branch's gate workflow. Both the lint
  and the admission's wiring verdict read the table.
- When you add a count to the admission's output, keep a separate "read to the end" marker. A default of 0 cannot tell
  "zero items" from "rejected before reading, or could not read".
- For a change that tightens the admission's conditions, put a "昇格の注意" section in the PR body and write what to
  confirm before the promotion (for example: while two or more PRs to the same target are open, no admission passes —
  decision 46).
- Deployment branch protection cannot use strict (Require branches to be up to date) or the merge queue. strict breaks
  the reachability of promotion, and the merge queue is limited to repositories owned by an Organization. Do not propose
  them again.

## 5. Changes that remove things from management

- When you open a PR that removes something from management with removed (`destroy = false`) or forget, first prepare a
  small PR that removes only the permission in `stateful_protection.allow` of `conftest/plan/decl.json`, so that the
  lead can merge it right after the promotion. After the apply, the address disappears from state, and the identity plan
  fails, including for unrelated PRs (merging in again does not fix it). The removed block itself emits nothing when it
  is not in state, so it may stay.
- If you hit that state, report the count of failed rules matched against the remaining declarations, and route the PR
  that removes the declaration to whoever owns the removing change. Do not fix it in your own PR.
- When merging a new line into a PR that removes a feature or declaration, search with `rg` whether the new entry points
  and tests you merged in read what you removed (decl.json fields, fixtures, addresses). CI tells you only through type
  errors and validate warnings.

## 6. When recording promotion results

- When asked to confirm "the diff of this env is only X", count the changing resources in the logs of each identity and
  workload job, and add the per-env counts to the `merge 可` message. checks' SUCCESS alone misses unintended diffs.
- When recording CI applies after a merge, pull the apply run for each merge commit, and write success only after seeing
  that each env's identity and workload apply jobs and the precheck and notify jobs are success, and the failure and
  revert jobs are skipped. On public surfaces, write only run IDs (11 digits), never job IDs (12 digits).
