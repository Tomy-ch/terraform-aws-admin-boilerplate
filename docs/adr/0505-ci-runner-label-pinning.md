# ADR-0505: Pin CI runner labels to a single declaration

- Status: Accepted
- Date: 2026-09-26
- Scope: repository-wide
- Related: ADR-0501, ADR-0503, ADR-0702

## Context

A label such as `ubuntu-latest` that GitHub Actions' `runs-on:` accepts changes what it points to at GitHub's convenience. GitHub announces the switch, but **it does not appear in this repository's history**. Nobody notices that checks have been running on a different OS since some day until something breaks.

This repository already pins two kinds of versions to a single declaration —— tool versions in `mise.toml` ([ADR-0501](0501-development-tooling-composition.md) (Compose verification and operations tools from existing tools) decision 19), and base images by digest ([ADR-0503](0503-tool-execution-form.md) (Keep one declaration of tools, and split execution into three paths) decision 10). Only the CI runner is left floating, and it is **the foundation that runs those two**. If the foundation moves, the meaning of the pinned layers above it moves too.

The failure mode is not that the version moves. It is that **the move does not show up in a diff**. When something breaks on the day of a migration, the only candidate causes that come up are changes in the repository.

GitHub's official documentation (`actions/runner-images`) says "if you want to avoid unnecessary migrations, specify the version explicitly in the yaml", so adopting versioned labels is not a deviation from official recommendation. It does not need the record of [ADR-0207](0207-default-value-policy.md) (Decide setting values on the grounds of official best practices, and do not expose them to users) decision 11.

**But versioned labels are not immutable either.** The same documentation says "runner image software is updated roughly weekly", and the contents keep moving under `ubuntu-24.04`. **What this decision stops is only the switch of the OS version** —— it is not a guarantee as strong as pinning by digest (ADR-0503 decision 10).

## Decision

1. The labels of the runners that `runs-on:` names are pinned by the single declaration `.github/runners-pin.toml`. The declaration holds pairs of `"<floating label>" = "<pinned label>"`.
2. **Do not write labels directly into workflows.** `make pin-runners-apply` writes the copies, and `make pin-runners-check` fails on drift from the declaration.
3. A label on neither side of the declaration **is an error**. Sequences, `group:` and `${{ }}` forms are treated the same way. An unreadable form is not let through as something missed ([ADR-0702](0702-repository-operations-substrate.md) (Make the repository operations substrate an independent area, implemented in Go) decision 14).
4. When the declaration has zero entries, or zero `runs-on:` were scanned, it does not return success ([ADR-0702](0702-repository-operations-substrate.md) (Make the repository operations substrate an independent area, implemented in Go) decision 13).
5. A version is raised by rewriting the declaration and running `apply`. **That diff is the migration itself.**

## Alternatives considered

### Option A: Keep using `-latest`

It takes no effort and moves onto new images automatically. It is not adopted because the switch does not appear in our history. When something breaks there is no change to refer to, and isolation stops at "something probably changed on GitHub's side".

### Option B: Write versioned labels directly into each workflow

No declaration and no tool are needed. It is not adopted because the same version scatters over 28 places in 20 files, and there is no longer a means to match them against each other. The problem this repository solves with `mise.toml` and lockfiles would be left unsolved for runners alone. The one place forgotten in an upgrade does not fail; it keeps running on a different OS.

### Evaluation

| Axis | Option A | Option B | Adopted |
| --- | --- | --- | --- |
| Security | Switches come in unannounced | Pinned, but the scattered copies drift | Pinned, and drift fails |
| Testability | Nothing to check | No means to match the copies against each other | The match between declaration and copies is judged by machine |
| Contract Clarity | Which OS the checks run on is not in any declaration | Which of the 28 places is canonical is undecided | One canonical |
| Maintainability | Zero effort | An upgrade is an edit in 28 places | An upgrade is an edit of one line of the declaration |
| Scope Control | No added responsibility, but nobody owns which OS the checks run on | The version scatters over 28 places, and no canonical is decided | The target is limited to `runs-on:` in `.github/workflows`, with one canonical |

For the definitions of the evaluation axes, see [ADR-0101](0101-architecture-principles.md) (Prefer guaranteeability over freedom).

## What is deliberately given up

- **Moving onto a new OS version without doing anything.** Migration becomes an explicit operation. The weekly image updates are still taken without doing anything —— GitHub-hosted runners provide no means to stop them.
- **The property of `-latest` that "automatically follows the version GitHub judged stable".** In exchange for us deciding whether to follow, if we do not decide, it stays old.

## Guarantee scope

- Guaranteed: every `runs-on:` matches the declaration. Labels on neither side of the declaration and unreadable forms of `runs-on:` do not pass silently. A run that lost its scan targets does not return success.
- Not guaranteed: that the pinned label exists on GitHub. Detection of the pinned target reaching EOL. **That the contents of the runner image are not updated under the same label** —— GitHub updates it roughly weekly and provides no means to pin it. Note that self-hosted runners and the form in which `runs-on` takes a set of labels cannot be introduced under this decision (decision 3 makes them an error). Introducing them falls under *Conditions for revisiting*.

## Verification

`make pin-runners-check` (`scripts/toolchain/pin-runners`) matches the declaration against each workflow's `runs-on:`. The pre-commit hook and the CI `pin-runners-check` job run it. The judgment is the same path as `apply`, run without rewriting, and has no separate implementation ([ADR-0702](0702-repository-operations-substrate.md) (Make the repository operations substrate an independent area, implemented in Go) decisions 10-12).

## Consequences

- `runs-on:` in `.github/workflows/**` becomes a generated copy. Editing it by hand fails the hook.
- A change that raises a version appears as one line of the declaration and the diff of the copies generated from it.
- When adding a new workflow, run `make pin-runners-apply`. If it is not run, the hook fails.

## Conditions for revisiting

- When GitHub stops providing versioned labels.
- When self-hosted runners, or the form in which `runs-on` takes a set of labels, are introduced.
- When it becomes necessary to detect the pinned target reaching EOL, or image updates under the same label —— a freshness mechanism like the ones `pin-actions` / `pin-images` have is needed. This decision does not have one.
- When GitHub provides a means to pin runner images by digest.
