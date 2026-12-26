---
name: tools-upgrade
description: >-
  Audit the tool versions pinned in `mise.toml` `[tools]` (and the Terraform provider versions pinned in `providers/providers.toml`) against upstream latest and apply the ones the user approves. The classification is not re-derived here — `make tool-cooldown-outdated` already resolves each tool's backend through `mise registry`, applies the window that backend deserves (14 days for GitHub Releases, 7 for package registries), and reports upgradable now / held by the window / upstream unconfirmed. This skill reads that verdict, hands every window-held entry to `/supply-chain-triage` when the answer would change what the user does, confirms the set, edits `mise.toml`, and re-runs the cooldown gate. Use on a routine cadence or after a security advisory. Do NOT use it to upgrade the Go runtime (`/go-upgrade` — the downstream propagation differs), to pin GitHub Actions or Docker images (`/actions-pin`, `/images-pin`), or to patch one advisory-named dependency.
---

# Tool Version Upgrade

Compare the tool versions that `mise.toml` `[tools]` pins against upstream latest, and upgrade them.

**Do not build the classification here.** `make tool-cooldown-outdated` already does it. It asks
`mise registry` to resolve each backend, applies the window that backend deserves (14 days through
GitHub Releases, 7 days through package registries), and outputs the classification. **A table copied here
drifts the moment mise changes** (the `tool-cooldown/` row of `scripts/README.md` states why).

**Terraform provider versions appear in the same audit.** The providers in `providers/.terraform.lock.hcl` are checked
against the registry window by their publication time on the Terraform Registry. To upgrade one, change its version in
`providers/providers.toml` and regenerate the canonical lock and the root locks with `make ai-tf-providers-lock`
(`providers/README.md`).

## Why the window is set by the backend, not the tool

A tag can be moved to another commit, so anything through GitHub Releases gets 14 days, the same as
`pin-actions` / `pin-images`. A package registry (go / npm / pypi) never changes a published version, so it gets
7 days, the same as `go-cooldown`.

**Language runtimes (`core:go`, `core:node`, `core:python`) also carry a release window.** Include them in the
audit result, and exclude them from this skill's upgrade candidates. To upgrade a runtime, check the candidate with
`make tool-cooldown-candidate` before rewriting the declaration (the `tool-cooldown/` row of `scripts/README.md`).

## When to Use

- A routine audit (monthly / quarterly)
- After a security advisory
- When a version the window held has cleared and you go to take it

Do NOT use it for:

- **The Go runtime** — `/go-upgrade`. The propagation to the copies (`scripts/go.mod` and the Dockerfile) differs
- **The node / python runtimes** — likewise, editing `mise.toml` requires `make versions-apply`
- Pinning GitHub Actions / Docker images — `/actions-pin` / `/images-pin`
- One dependency an advisory names — that is a `go.mod` matter, not this skill's subject

## Arguments

| Token | Meaning | Default |
| --- | --- | --- |
| `advisory` | A run started from an advisory. Send every window-held entry to `/supply-chain-triage` | An audit (triage does not run by default) |

## What you may change

Invoking this skill counts as an instruction to edit configuration files at the repository root (`AGENTS.md` *Instruction by invoking a skill*). Touch only the following.

- `mise.toml` `[tools]` — **only the entries the user explicitly approved**
- `providers/providers.toml` — likewise only the approved providers. The lock only as the output of `make tf-providers-lock`
- `.github/tool-cooldown-bypass.toml` — only when you can write a reason and an expiry (ADR-0702 decision 18)
- `scripts/go.mod` / `docker/tools/Dockerfile` — only as the output of `make versions-apply`
- `docker/tools/node/package.json` / `docker/tools/node/pnpm-workspace.yaml` / `docker/tools/node/pnpm-lock.yaml` — only as the output of `make versions-apply` and `make node-tools-lock`
- `python/graphify.in` / `python/pylock.graphify.toml` — only as the output of `make versions-apply` and `make py-lock`

**Not released**: `AGENTS.md` / `LICENSE` / Accepted ADR bodies, and generated artifacts (*Trip-wires* 4).

## Steps

### 1. Take the audit

```sh
make tool-cooldown-outdated
```

The output carries three counts: **upgradable now / held by the window / upstream unconfirmed**.

**Do not proceed while "upstream unconfirmed" is non-zero.** It is not the same as "latest". Reading what could not be
confirmed as "unchanged" is the failure shape this repository keeps closing off (ADR-0702 decision 14). With even one
entry the command exits non-zero, and the breakdown is in the `上流を確認できなかった` section of the same output. Do
not try to clear it by re-running, and do not skip it as noise. Read that section.

### 2. Triage the window-held entries (only when the decision would change)

A window-held entry is held **only by a proxy: days since publication**. The questions the proxy tries to answer —
whether the publisher is unchanged, whether the artifact matches its source, what changed, whether a new dependency
appeared — can be answered directly.

Run `/supply-chain-triage` **only when the answer changes what a person does**.

| Situation | Triage? |
| --- | --- |
| A routine audit where waiting is fine | ❌ Waiting is the answer |
| An advisory exists and the fix is only in the new version | ✅ Waiting means "staying vulnerable" |
| The user asked "is it safe to take it now" | ✅ |

Triage only reports. It touches no declaration, no bypass, and no window.

### 3. Confirm the proposal

List the entries in Japanese, by class. For each window-held entry, add **when the window clears**, so that "wait"
is a choice. Then use `AskUserQuestion` (`multiSelect: true` when there are several) to **settle the set to upgrade**.

```text
ツール版の棚卸し（GitHub 14日 / レジストリ 7日）

✅ 今すぐ上げられる
  - <tool>: X.Y.Z → A.B.C（公開 N 日前）

⏳ 窓待ち
  - <tool>: X.Y.Z → A.B.C（公開 N 日前、明けるのは YYYY-MM-DD）

❓ 上流を確認できず
  - <tool>: 理由

ランタイム（候補から外す）: go / node / python —— 上げるときは make tool-cooldown-candidate で照らす
```

### 4. Edit `mise.toml`

Rewrite only the approved entries. **Do not upgrade anything unapproved "while you are at it".**

### 5. Propagate to the copies

If you upgraded `go` / `node` / `python`, the copies (`scripts/go.mod`, `docker/tools/Dockerfile`) follow.

```sh
make ai-versions-apply
```

But **upgrading a runtime is not this skill's job**. `/go-upgrade` owns `go`, including the digest re-pin that comes
with it.

If you upgraded an `npm:` tool (`npm:markdownlint-cli2` / `npm:@commitlint/cli`), copy the version into
`docker/tools/node/package.json` and regenerate the lockfile. The `npm:` key in mise.toml only declares the version,
and the tool is installed from that lockfile (ADR-0503 decisions 1 and 17). Without regenerating the lockfile, CI and
`RUNNER_MODE=host` startup fail on a frozen mismatch.

```sh
make ai-versions-apply
make ai-node-tools-lock
make ai-node-tools-lock-check
```

If you upgraded a `pypi:` tool (`pypi:graphifyy`), copy the version into `python/graphify.in` and regenerate the lockfile.
As with `npm:`, the key in mise.toml only declares the version, and the tool is installed from that lockfile
(ADR-0503 decisions 1 and 17). Without regenerating the lockfile, `make py-lock-check` fails on drift from the
declaration, and the image build and `RUNNER_MODE=host` startup fail at sync. If the window on a transitive dependency
catches `make py-lock` and it fails, wait for the window to clear (there is no way out of the window).

```sh
make ai-versions-apply
make ai-py-lock
make ai-py-lock-check
```

### 6. Verify

```sh
make tool-cooldown-audit     # 全件を並べる。窓では落とさない
make ai-tool-cooldown-gate BASE=origin/$(make -s base-branch)
```

`versions-check`, `go-lint` and `go-test` are left to CI (*Commands to use* in `AGENTS.md` decides whether to run a check locally). CI selects
them by the changed files (`paths` in `.github/settings/checks.json`). Report the selected ones as 「CI で確かめる」 and the others as not applicable.

`gate` compares against the base ref and fails. **If the window catches something, it is working correctly.** Go back
to §2 before writing a bypass.

`audit` / `gate` both fail on entries in `.github/tool-cooldown-bypass.toml` that are **expired, longer than three
months, or match nothing**. An invalid entry loses its effect, so an expired bypass never keeps letting that tool through.

### 7. Report

The versions upgraded, the versions the window held back with the dates they clear, the triage verdict if triage ran,
the output of each gate you ran, and the gates left to CI. **Do not commit or push.**

## Notes

- **Do not treat an entry whose upstream you could not confirm as "latest".** Do not finish the report while the count is non-zero.
- **A bypass is the last resort.** Do not suppress what you cannot give a reason for; fix the value itself (ADR-0501 decision 13).
  A bypass needs an expiry, and an expired, over-three-months, or targetless entry fails the gate (ADR-0702 decision 18).
- Do not take an "upgrade" that lowers a version. A resolved version smaller than the pin is a resolution failure.
- Run tools directly. Do not wrap them in a version manager subcommand (ADR-0501 decision 20).
- This skill does not push.

## Checklist

- [ ] Ran `make tool-cooldown-outdated` and reported the three counts as is
- [ ] Did not proceed while "upstream unconfirmed" was non-zero
- [ ] Triaged window-held entries only when the answer changes what a person does
- [ ] Added **the clearing date** to each window-held entry so that "wait" is a choice
- [ ] Settled the set to upgrade with `AskUserQuestion` and rewrote only what was approved
- [ ] If a runtime was upgraded, ran `make ai-versions-apply` (sent `go` to `/go-upgrade`)
- [ ] If an `npm:` tool was upgraded, ran `make ai-versions-apply` and `make ai-node-tools-lock`, and `make ai-node-tools-lock-check` passed
- [ ] If a `pypi:` tool was upgraded, ran `make ai-versions-apply` and `make ai-py-lock`, and `make ai-py-lock-check` passed
- [ ] Ran `tool-cooldown-audit` / `gate` and reported the output as is, and reported `versions-check` / `go-lint` / `go-test`
      as 「CI で確かめる」 or as not applicable
- [ ] If a bypass was written, wrote its reason and expiry
- [ ] Did not commit / push
