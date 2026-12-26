---
name: resolve-merge
description: >-
  Resolve a requested merge or check its derived files after a clean merge (「merge の衝突を解いて」). Use --dry-run for classification only. Hand back semantic conflicts and conflicting declarations. Excludes rebase, squash and force-push.
---

# Resolve Merge

Land a merge correctly. Sort the conflicted paths into classes, and apply the mechanical resolution each class
already has. **If even one thing remains that cannot be resolved mechanically, stop with its markers left in place.**

## Contract

| | |
| --- | --- |
| **Owns** | Classifying the conflicted paths, and the mechanical resolution per class (regenerate / re-run the resolver / union / re-propagate derived files) |
| **Never** | Resolve a semantic conflict in the implementation / pick one side of a generated file / rebase, squash or force-push / decide which side of a declaration is right |
| **Starts when** | Right after running a merge (**whether or not it conflicted**) |
| **Stops when** | Even one thing remains that cannot be resolved mechanically — stop there with the markers left in place, and do not commit |

## Why this exists

**In this repository, most of the files that conflict markers land in are files nobody should edit by hand.**
The bullfrog step's `with:` and the `runs-on:` lines in `.github/workflows/*.yaml`, the pin lockfiles,
the `go` line in `scripts/go.mod`, the `FROM` tag in `docker/tools/Dockerfile` — each of them has a generator or
a resolver, and **none of them has a "right side"**.

Picking one side gives the worst outcome — a file with no markers, a file that passes review, and
**a file that can no longer be regenerated from its canonical source**. `egress-check` / `pin-*-check` / `versions-check`
catch it later, but they catch it on someone else's Pull Request, as a failure in code that person never touched.

The second reason is quieter. **Not conflicting does not mean done.**
The bullfrog `with:` is generated from `.github/egress.toml` — if two branches each add a different job,
not a single line conflicts as text, yet the generated file goes stale. **A skill named after conflicts is
not invoked in exactly that case.** That is why this skill is named after the merge.

## Arguments

| Argument | Effect |
| --- | --- |
| `--base=<ref>` | Use this base instead of resolving one. Required when a hotfix line is involved (Step 1) |
| `--class=<csv>` | Handle only the given classes. Report the rest and do not touch them |
| `--dry-run` | Output only the classification and the plan. Change nothing |

## Step 1 — Resolve the base and merge

If the merge is already done or in progress, do not run it again; go to Step 2. Under dry-run, do not fetch, merge, generate or stage; return only the classification and the plan. An explicitly given base takes precedence. When none is given and a hotfix is involved, ask first. The commands below are the ordinary path for a new merge with no base given.

`AGENTS.md` *Git conventions* governs this. Two things decide correctness here.

- **The Pull Request's `baseRefName` wins.** It is where that branch is already trying to merge.
  Only when there is no PR does `make base-branch` resolve the live release line from the actual state of `origin`.
  **Never take it from `refs/remotes/origin/HEAD` or from `gh repo view --json defaultBranchRef`** —
  both answer a line one generation old without warning.
- **Merge, not rebase.** `AGENTS.md` forbids rebase, and rebase also actively breaks append-only files
  — the same content re-lands on both sides under different hashes and reads as two independent additions.

```bash
BASE=$(gh pr view --json baseRefName -q '.baseRefName' 2>/dev/null || make -s base-branch)
test -n "$BASE" || { echo "ベースを解決できませんでした"; exit 1; }
git fetch origin "$BASE"
git merge --no-commit --no-ff "origin/${BASE}"
```

**When a hotfix line is involved, ask instead of resolving.** `make base-branch` looks only at `release/*`, so
it never names a hotfix. Guessing the base from the branch name is a guess in the place where a guess costs the most.
Take `--base=<ref>` from a human.

## Step 2 — Classify every conflicted path

```bash
git diff --name-only --diff-filter=U
```

| Class | Paths | Resolution |
| --- | --- | --- |
| Generated inline block | The bullfrog step's `with:` in `.github/workflows/*.yaml` | Do not pick lines. The canonical source is `.github/egress.toml`. Resolve it first, then `make ai-egress-apply` |
| Pin lockfile | `.github/actions-pin.toml`, `docker/images-pin.toml` | Do not pick lines. `make pin-actions-resolve` + `apply` / `pin-images-resolve` + `apply` |
| Generated line | `runs-on:` in `.github/workflows/*.yaml` | Do not pick lines. The canonical source is `.github/runners-pin.toml`. Resolve it first, then `make ai-pin-runners-apply`. **It has no marker, so it cannot be told apart from hand-written lines** — even without a conflict, it drifts if one side added a workflow |
| Version copy | The `go` line in `scripts/go.mod`, the `FROM` tag in `docker/tools/Dockerfile` | The canonical source is `mise.toml`. Resolve it first, then `make ai-versions-apply` |
| Dependency lockfile | `scripts/go.sum` | Do not pick lines. `go -C scripts mod tidy` |
| Protection settings | `.github/settings/checks.json`, and the hand-written part of `.github/settings/rulesets/*.json` | **Do not union.** A mechanical union silently restores a check one side removed from required. Hand the intent of the declaration back to a human |
| Generated regions of the rulesets | The include and the list of required contexts (`required_status_checks`) in `.github/settings/rulesets/*.json` | Do not pick lines. Resolve `branches.json` and `checks.json` first, then `make ai-repo-settings-apply` |
| Append-only index | The table in `docs/adr/README.md`, the table in `usecases/<use-case>/docs/adr/README.md` | The union of both sides' entries — **but if the same number appears on both sides within the same scope, pass it to Step 5** |
| ADR body | `docs/adr/*.md` | **Both sides changed the same ADR.** Choosing one is a change to a decision and a stop point (ADR-0001 decisions 2 and 3), so hand it back to a human. Return a `Status` conflict (the `Superseded by` target, `Deprecated`) as a judgment on which successor to adopt. Return a body conflict checked against the shape of change decision 2 prescribes, stating whether it is a clash between two decision changes or a violation of immutability |
| Provider version declaration | `providers/providers.toml` | **Not mechanical.** Which version to adopt is a provider-update decision, so hand it back to a human |
| Terraform lockfile | `providers/.terraform.lock.hcl`, the root `.terraform.lock.hcl` | Do not pick lines. Resolve `providers/providers.toml` first, then `make ai-tf-providers-lock` (rebuilds the canonical lock and copies it to the roots). If the declaration did not conflict, the root lock takes `make ai-tf-lock-apply` |
| Implementation | Everything else | **Not mechanical.** Hand it over with the markers left in place |

Finish the classification first. **A path that matches no row is implementation by default** — because that is the safe direction.
Handing over something mechanical costs one message. Mechanically "resolving" something semantic costs a silent wrong merge.

## Step 3 — Apply per class

Resolve in dependency order. **Canonical sources first, generated files after.**

In the generation classes the work is the same every time, and it is worth saying plainly — **do not merge the file.
Delete the conflict and rebuild.** Take the canonical source (`.github/egress.toml`, `mise.toml`) from both sides, resolve it
if it conflicted, and then run the generator.

For the pin lockfiles, run the resolver without reconciling entries. A lockfile is a tag → SHA
cache, and **a hand merge can leave an entry whose SHA never corresponded to that tag**
— and downstream checks treat it as authoritative.

**`pin-*-resolve` goes to the network and hits the cooldown.** If the window catches it, it is working correctly
(`$repo-ops` §5). Do not force it through.

## Step 4 — Rebuild the derived files that did not conflict

**Run this even if Step 2 found nothing. And say that you ran it.**

```bash
make ai-versions-check        # 落ちたら tmp/ai-logs/versions-check.txt を読み、ずれのときだけ make ai-versions-apply
make ai-egress-check          # 同じく、ずれのときだけ make ai-egress-apply
make ai-pin-runners-check     # 同じく、ずれのときだけ make ai-pin-runners-apply
make ai-pin-actions-check
make ai-pin-images-check
make ai-tf-lock-check         # 同じく、ずれのときだけ make ai-tf-lock-apply
```

Run each `check` on its own line, and do not chain it to `apply` with `||`. `make ai-<target>` also returns failure when it cannot start the check, for example
when the same target is running in another window, so chaining runs the generator even when no drift was detected. When it fails,
first look at the one line `make ai-<target>` printed. If it is `make <target> が exit N で失敗しました。ログ: …`, this check
ran: read the log it names, and run the matching `apply` only when it reports drift from the declaration.
Otherwise (for example, it was already running and stopped before starting the child), do not use the earlier run's log as evidence. Run the check again, or
hand it over as unverified.

`check` goes first because `resolve` goes to the network and hits the cooldown — running the resolver every time
when nothing drifted produces, on every merge, a failure that only means the window caught it.

**A derived file goes stale from the other side's changes, not because it conflicted as text.**
Skip this step and you get a merge that is green locally and red on the next, unrelated Pull Request.

## Step 5 — There are only two ways to finish

**If everything was resolved mechanically** — report the classes you resolved, and what you rebuilt even though it did not conflict.
Run `git add`, but **do not commit** — `$commit` owns that.

**If even one thing remains** — **stop with the markers left in place.** State the remaining paths and why they are not
mechanical. Include what you partly resolved in the report.

Always hand the following back to a human.

- A semantic conflict in the implementation
- **The same ADR number appearing on both sides** — the renumbering of ADR-0001 decision 7 ran on both sides.
  A number is not an identity, so a human decides which side to renumber
- **A conflict in an Accepted ADR's body** — return a conflict between `Status` updates (the `Superseded by` target, `Deprecated`) as a judgment on which successor to adopt, and return a body conflict checked against the shape of change decision 2 prescribes, stating whether it is a clash between two decision changes or a violation of immutability (ADR-0001 decisions 2 and 3)
- **A conflict in a protection-settings declaration** — one side may have removed a check
- A conflict in a declaration itself (the same key in `mise.toml`, the same job in `.github/egress.toml`)

## Do / Do NOT

- Run Step 4 whether or not anything conflicted, and say that you ran it
- Rebuild generated files. Run the resolver for lockfiles
- Treat a path that matches no class as implementation
- Hand over what remains with its markers left in place
- Forbidden: rebase / squash / force-push (`AGENTS.md` *Trip-wires* 7)
- Forbidden: pick one side of a generated file
- Forbidden: mechanically union the required contexts of the protection settings
- Forbidden: resolve an Accepted ADR's body
- Forbidden: commit

## Checklist

- [ ] The base is the PR's `baseRefName`, or `make base-branch` when there is none. It was not taken from `origin/HEAD`
- [ ] It is a merge, not a rebase
- [ ] Every conflicted path was classified (those matching nothing were treated as implementation)
- [ ] Canonical sources were resolved first, generated files after
- [ ] **The derived files that did not conflict were rebuilt too** (`check` went first)
- [ ] What could not be resolved mechanically was handed over with its markers left in place
- [ ] Nothing was committed
