---
name: go-upgrade
description: >-
  Upgrade the Go runtime this repository's operations tooling (`scripts/`) is built on. The target version is confirmed with the user, `mise.toml` `[tools] go` is updated, `make versions-apply` propagates it to `scripts/go.mod` and `docker/tools/Dockerfile`, and the base-image digest is re-pinned — which is where the two are coupled, because a just-published `golang:` image has no aged digest to step back to and `pin-images-resolve` fails closed by design. Optionally bundles a Go module dependency refresh, which the cooldown gate then judges. Use it when moving to a new Go release. Do NOT use it to bump other pinned tools (inventory the other `mise.toml` `[tools]` entries with `make tool-cooldown-outdated`), to refresh only a digest (`/images-pin`), or to patch one vulnerable dependency.
---

# Go Version Upgrade

The procedure for upgrading the Go version that the operations tooling under `scripts/` uses. **Go in this repository is the
implementation language of the operations tooling, not the language of the deliverable (Terraform)** (ADR-0702 decision 6). Upgrading it does not affect `modules/`.

## First Step: Confirm the target version

**Call `AskUserQuestion` right after startup.** Even if the arguments or the previous message contain something that looks like a version, do not adopt it silently.

1. Read `go` under `[tools]` in `mise.toml` and state the current version.
2. Ask with `AskUserQuestion`: "Specify the Go version to upgrade to (e.g. `1.27.2`)". Include the current
   version. If a candidate is in context, present it as "Candidate: `X.Y.Z`" and have the user confirm it.
3. Confirm it has the form `X.Y.Z`. From here on it is `<TARGET>`.

**Do not touch a single file until the version is confirmed.**

## Prerequisites

- Do not work on a protected branch. The protected set is held by `conditions.ref_name.include` of
  each ruleset under `.github/settings/rulesets/` (generated from `.github/settings/branches.json`).
- Cut the working branch from the latest release line. `make base-branch` resolves it from the actual state of `origin`
  — `gh repo view --json defaultBranchRef` returns a stale answer.

```sh
BASE=$(make -s base-branch)
git fetch origin "$BASE"
git switch -c feature/go-upgrade-<TARGET> "origin/$BASE"
```

`git switch -c … origin/release/*` **sets the new branch's upstream to the protected branch**. Always make the first
push explicit with `git push -u origin <branch>` (`repo-ops` §2).

## What you may change

Invoking this skill counts as an instruction to edit the configuration files at the repository root (`AGENTS.md` *Instruction by invoking a skill*). Touch only the following.

- `[tools] go` in `mise.toml`
- `scripts/go.mod` / `scripts/go.sum` (written by `make versions-apply` and `go mod tidy`)
- The `FROM golang:` tag in `docker/tools/Dockerfile` (written by `make versions-apply`)
- `docker/images-pin.toml` (written by `make pin-images-resolve`)
- The go entry of `mise.lock` (written by `make mise-lock`)

**Not lifted**: `AGENTS.md` / `LICENSE` / the bodies of Accepted ADRs, and generated artifacts (*Trip-wires* 4).

## Steps

### 1. Read the release notes

Read the changes in `<TARGET>` at <https://go.dev/doc/devel/release>. A behavior change in the standard library the operations tooling uses
(`os/exec` / `encoding/json` / `regexp` / `path/filepath`) can silently change a gate's verdict.

### 2. Edit `mise.toml`

Before editing `mise.toml`, check `<TARGET>` against the supply-chain window on the working branch (`make ai-tool-cooldown-candidate TOOL=go VERSION=<TARGET>`).
If it is inside the window, stop the procedure, gather evidence with `/supply-chain-triage` (the procedure for language runtimes is `.claude/skills/supply-chain-triage/references/language-runtimes.md`), and hand back to a human the choice between waiting and listing it with an expiry in `.github/tool-cooldown-bypass.toml`. If the publish time cannot be fetched,
the bypass does not let it through — do not proceed until the provenance is confirmed and the check is re-run. If you check after raising `mise.toml`, the mise shim can install and run the new Go.

```toml
[tools]
go = "<TARGET>"
```

**This is the only source of truth for the version** (ADR-0501 decision 19). Everything else is a copy, and step 4 propagates it.

### 3. Switch the local Go — **the user's job**

The make targets from step 4 on build tools with the host go (the mise shim points at the version in mise.toml), so finish this step first.

```sh
mise install go
go version
```

**The agent does not run `mise install`** (`AGENTS.md` *Introducing tools*: do not install on your own judgment).
Ask the user to do it and to confirm that `go version` returns `<TARGET>`.

### 4. Propagate to the copies

```sh
make ai-versions-apply
make ai-mise-lock
make ai-versions-check
```

The `go` directive in `scripts/go.mod` and the two `FROM golang:` lines in `docker/tools/Dockerfile` are brought into line.
**Do not edit them by hand** — the mapping is held by `rules` in `scripts/toolchain/versions/main.go`.

`mise.lock` also holds the go version. `make mise-lock` writes it, and the lock-check of `versions-check` checks it. Do not edit it by hand.

`make mise-lock` rewrites the entries of every tool. Confirm that `git diff mise.lock` shows only the go entry. If any other entry changed, do not proceed to step 5; report it.

CI passes `go-version-file: scripts/go.mod` to `actions/setup-go`, so **no workflow edit is
needed**. If anything hard-codes the version as a string, that is a copy that belongs in the `versions` mapping.

### 5. Re-pin the base-image digest — **this is the coupling point**

The previous step changed the tag, but **`@sha256:...` still points at the old image**. Docker gives the digest
precedence, so as it stands the build silently pulls the old image.

```sh
make pin-images-resolve
make ai-pin-images-apply
make ai-pin-images-check
```

**In most cases `resolve` fails closed here.** A new `golang:` tag has no previous entry in the lockfile,
and because it was just published it is inside the `PIN_IMAGES_MIN_AGE_DAYS` window (default: `PinWindowDays` of `scripts/lib/cooldown`) — **there is nothing to step back to**.
Rule 3 of `images-pin` refuses to adopt it and exits non-zero. This is the design, not a failure.

> **A Go upgrade cannot land until the window for its base image has passed.**

There are only two moves, and **a human chooses either one**.

| Move | Condition |
| --- | --- |
| Wait until the window passes | Default. Report the date on which `resolve` becomes able to adopt it |
| Bootstrap with `days=0` | When, after gathering evidence with `/supply-chain-triage`, the decision is made to accept the risk |

**Do not force `resolve` through. Do not leave the tag and the digest out of step in the tree.** Both create "building with the old
image while believing it was upgraded to the new version".

### 6. Tidy the dependencies

```sh
go -C scripts mod tidy
```

### 7. (Optional) Refresh the Go module dependencies

A Go upgrade is a natural moment to revisit dependencies, but **mixing them into the same change makes it impossible to tell which one caused
a failure**. Ask with `AskUserQuestion`.

- **Up to the latest minor** (`go get -u ./...`)
- **Patch only** (`go get -u=patch ./...`) — the safe side
- **Do not touch** — upgrade only the Go version

Do not raise major versions automatically (`go get -u` does not cross them by design).

After refreshing, **`make ai-go-cooldown-gate BASE=origin/$(make -s base-branch)` judges it** — a just-published
version stops at the 7-day window. If it stops, read `repo-ops` §5. **Bypass only when you can write a reason and an expiry**
(ADR-0702 decision 18).

### 8. Verify

`versions-check` ran in step 4 and `pin-images-check` in step 5, right after the files they compare were written. Do not run them
again: report those results as of that point, and leave the final state, which steps 6 and 7 can change, to CI. `go-tidy-check`,
`go-fmt-check`, `go-lint` and `go-test` are left to CI too (*Commands to use* in `AGENTS.md` decides whether to run a check locally). Report them as 「CI で確かめる」.

If `make` fails with `go: command not found`, see `repo-ops` §1. Report a failed gate exactly as it reported
itself — **never report through a filter that drops lines or counts**.

### 9. Report

The version upgraded to, that the copies were in line at step 4, the digest state (re-pinned, or stopped at the window, and if stopped, when it passes),
the scope of the dependency refresh if any, the verdict of each gate you ran, and the gates left to CI. **Do not commit or push** — `/commit` and `/submit-pr` are
their owners.

## Notes

- **Do not edit `scripts/go.mod` / the Dockerfile by hand.** `make versions-apply` is their owner.
  Edit `mise.toml` and re-run it.
- **The `go` directive is a lower bound on the language version.** A lower value still builds, so a drift goes unnoticed by
  everyone — that is why `versions-check` exists (`repo-ops` §7).
- A Go upgrade does not affect the Terraform in `modules/`. The version of the execution engine is held by a separate entry in `mise.toml`.
- This skill does not push.

## Checklist

- [ ] Confirmed `<TARGET>` with `AskUserQuestion`
- [ ] Read the release notes
- [ ] Before editing `mise.toml`, `make ai-tool-cooldown-candidate TOOL=go VERSION=<TARGET>` passed on the working branch (if inside the window, handed back to a human via `/supply-chain-triage`; if the publish time could not be fetched, did not proceed)
- [ ] Edited `[tools] go` in `mise.toml`
- [ ] Asked the user to switch the local Go before propagating to the copies (the agent does not install)
- [ ] `make ai-versions-apply` passed
- [ ] Rewrote `mise.lock` with `make ai-mise-lock`, and `versions-check` passed
- [ ] Re-pinned the digest. **If rule 3 closed it, that is the expected result for a new image**
      — handed the choice between waiting and `days=0` back to a human, did not force it through, and left no tag/digest drift
- [ ] `go -C scripts mod tidy`
- [ ] (Optional) Confirmed the dependency refresh with `AskUserQuestion`, and reported the verdict of `go-cooldown-gate`
- [ ] Reported the output of `versions-check` / `pin-images-check` as is, and `go-tidy-check` / `go-fmt-check` / `go-lint` /
      `go-test` as 「CI で確かめる」
- [ ] Did not commit or push
