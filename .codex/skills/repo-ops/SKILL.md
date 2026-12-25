---
name: repo-ops
description: >-
  Operational runbook for this repository's recurring, easy-to-trip-on gotchas — the container / host split of the tool runner, the supply-chain cooldown and pin gates, the lefthook hooks and their relationship to CI, and the branch / base resolution that several commands depend on. Read-only knowledge skill: it names the exact command, it does not silently mutate state. Use it for a symptom — 「make が go: command not found で落ちる」「push が bad revision で止まる」「触っていないのに pin / cooldown / egress のゲートが落ちる」「PR が required check を待ったまま進まない」「trivy が所見なしと言うが本当に見たのか」「hook の summary の記号の意味が分からない」. Do NOT use it for a goal with no symptom behind it (`$how-to`), or to explain how something works rather than how to recover (`$repo-truth`).
---

# Repo Ops Runbook

An index for looking up the fix from a symptom. **It is a lookup table, not a procedure** — find the symptom and read its section.
Show the user any step that changes state. A human applies it to AWS or GitHub settings.
When a step cannot be undone (touching a protected branch, rewriting history, applying to a real environment),
follow `AGENTS.md` *Trip-wires* and **stop without running it**.

Most symptoms in this repository come from the following three facts.

1. **A check can run in two places.** `RUNNER_MODE=container` (the default) runs inside an image built from
   `mise.toml`. `RUNNER_MODE=host` runs the prepared tools directly. CI calls it in host mode. **A check is defined
   in one place only. The only difference is the launch prefix** (ADR-0503 decision 8).
2. **Gates fail closed.** pin / cooldown / egress / versions all treat input they cannot judge as an error,
   not as something to let slip. **When a gate fails on something you did not touch, it is usually working
   correctly.**
3. **The base branch is resolved from the actual state of `origin`.** The GitHub default branch lags behind the
   live release line. A tool that trusts it returns an answer one generation old.

## Contract

| | |
| --- | --- |
| **Owns** | The index from known operational symptoms to fixes (§1 onward), and where the canonical for each question lives (§0) |
| **Never** | Invent a procedure not in the index / make design decisions / run an operation that cannot be undone |
| **Starts when** | A symptom, a failed gate, or unexpected behavior is presented |
| **Stops when** | The symptom is not in the index (go to `$how-to` / `$repo-truth`), sources contradict each other, or the request exceeds what is permitted |

## Symptom index

| Symptom | Where the fix lives |
| --- | --- |
| You do not know which document is canonical | §0 |
| `make` fails with `go: command not found` / `docker: not found` | §1 |
| `git push` stops with `fatal: bad revision '<branch>'` | §2 |
| A bare `git push` is about to target / has targeted a protected branch | §3 |
| A PR does not progress, waiting on a required check | §4 |
| `trivy-*` says "no findings", but you doubt it actually looked | §5 |
| `egress-check` fails | §5 |
| A cooldown gate rejects the version you just declared | §6 |
| A pin check fails for a reason other than drift | §7 |
| `versions-check` fails | §8 |
| pre-push `secret-scan` reports a secret you did not add | §9 |
| You cannot read the symbols in the hook summary / cannot tell what ran | §10 |
| `adr-lint` fails | §11 |
| It passes locally but fails in CI (or the reverse) | §12 |

## 0. Where the canonical lives

**Searching the index for a feature name is not enough.** `AGENTS.md` says so — a document is placed under the name
of the concern it owns, not under the name of the thing you are looking for.

| What you want to answer | Where to read | What looks authoritative but is not |
| --- | --- | --- |
| Which make target runs what | The `.PHONY: <name> ## <description>` declarations in `.makefiles/**/*.mk` (the canonical list) | `make help` and the table in `.makefiles/README.md`. **Both are lists generated from the declarations. Do not edit them by hand** |
| Why it was decided that way | `docs/adr/` (the repository-wide list is `docs/adr/README.md`, the use-case list is `usecases/<use-case>/docs/adr/README.md` — **each is the only place the list for that scope exists**) | A superseded ADR. Check its Status |
| A use case's responsibility boundary and public contract | `usecases/<use-case>/README.md` | — |
| Decisions specific to that use case | `usecases/<use-case>/docs/adr/` | A root ADR. Do not override it (ADR-0001 decisions 17-19) |
| What each tool of the operations tooling solves | `scripts/README.md` | The tool's code alone. The **why** is not there |
| Test viewpoints for the operations tooling | The *Test Strategy* section of `scripts/README.md` | — |
| Workflow rules and the thinking behind required checks | `.github/workflows/README.md` | — |
| What a gate or hook actually inspects | `.github/workflows/*.yaml`, `.lefthook.yaml` | A skill's body. A skill follows the README, not the reverse |
| Tool and runtime versions | `mise.toml` (everything else is a copy — §8) | `scripts/go.mod`, Dockerfiles — both are copies |
| Protection settings | `.github/settings/rulesets/`, `.github/settings/checks.json` and `.github/settings/README.md` | The GitHub admin screens. The declaration is canonical (ADR-0603 decisions 4-7) |
| What you may change and the protected documents | `AGENTS.md` | — |

### Do not cite generated copies as authority

The regions terraform-docs writes into `README.md`, the inline blocks written by `make egress-apply` / `pin-actions-apply` /
`pin-images-apply` / `versions-apply`, and `.terraform.lock.hcl` —
none of these is canonical. They are copies. They follow after the canonical (`.github/egress.toml`, `*-pin.toml`, `mise.toml`)
moves. **They are tracked, so they are not excluded from search and they rank equally with the canonical.**

Each canonical document has its Japanese translation `X.ja.md` beside it (ADR-0701 decision 7). The translation follows the canonical. Cite the canonical `X.md`, not the translation.

### When sources disagree

Follow `AGENTS.md` *Order of precedence* — `AGENTS.md` → root Accepted ADRs →
Accepted ADRs under `usecases/<use-case>/` → the user's instructions. For design intent and implementation policy,
**README > Code > SKILL**. **When two sources that claim authority disagree, stop there**
(*Trip-wires* 5) — noticing is the job. Resolving it is not.

## 1. `make` fails with `go: command not found`

The tools are installed by mise, and its shims are not on `PATH`. **Do not wrap commands in a version manager's subcommand**
(ADR-0501 decision 20) — what you fix is `PATH`, not a wrapper.

```sh
eval "$(mise activate zsh)"     # 対話シェル
export PATH="$HOME/.local/share/mise/shims:$PATH"   # 非対話・スクリプト
```

When `docker` is not found, it is a different symptom: `RUNNER_MODE=container` (the default) cannot start the
tool runner. If the check can run with the host's tools, add `RUNNER_MODE=host`.

```sh
make ai-go-test RUNNER_MODE=host
```

**Some checks work only on the host.** `base-branch` / `release` / `pin-images-*` are
defined with `RUN_SCRIPT_HOST` and need git credentials or the host's docker. Do not force
`RUNNER_MODE=container` on them.

## 2. `git push` stops with `fatal: bad revision '<branch>'`

The pre-push lefthook tries to diff against the name `origin/HEAD` points to, **as a bare rev**, and fails.
`git clone` creates a local ref for the default branch, but **a checkout whose default branch changed after the clone
does not have it**.

```sh
git symbolic-ref --short refs/remotes/origin/HEAD   # 例: origin/release/v0.1.0
git branch release/v0.1.0 origin/release/v0.1.0     # checkout はしない
```

`git branch` only creates a ref. It is not a checkout of a protected branch (*Trip-wires* 7
forbids the checkout). **Do not bypass it with `--no-verify`** — that skips `secret-scan` entirely.

## 3. A bare `git push` targets a protected branch

`git switch -c <new> origin/release/vX.Y.Z` **sets the new branch's upstream to the protected branch**.
In this state, `git push` with no arguments goes to the protected branch.

```sh
git config --get branch.$(git rev-parse --abbrev-ref HEAD).merge   # refs/heads/release/... なら該当
git push -u origin <new-branch>                                     # 明示 refspec で上流を張り替える
```

**Always do the first push with an explicit refspec.** After the upstream is replaced, a bare `git push` is safe.

## 4. A PR does not progress, waiting on a required check

The job that reports the required context does not exist, or has not reached the report.

```sh
gh api "repos/<owner>/<repo>/rules/branches/$(make -s base-branch | sed 's|/|%2F|g')" \
  -q '.[] | select(.type=="required_status_checks") | .parameters.required_status_checks[].context' | sort
gh pr checks <PR> | awk -F'\t' '$2=="pass"{print $1}' | sort
```

When the difference is on the "declared but not reported" side, that workflow does not exist, or its `on:`
filter did not start it. **Do not put `branches:` / `paths:` filters on a `pull_request` trigger**
(ADR-0603 decisions 16-18) — an excluded PR gets no run, and GitHub keeps waiting for a check that never reports.
Put the start condition in the job's `if:`. A skipped job reports skipped, and that counts as success.

## 5. A check says "no findings", but it did not look

**This shape is the most expensive failure in this repository.** A real case: `trivy-fs` could not fetch the
vulnerability DB and died with FATAL. Reading only the bottom of the log made it look like "no findings". When the egress
allowlist was fixed, one HIGH CVE appeared on the spot.

When in doubt, **read the gate's exit code and the line that reports the scan count**. A check that does not report a count
violates ADR-0702 decision 13, so that itself is a finding.

`egress-check` fails when `.github/egress.toml` (the canonical) was changed and not propagated.

```sh
make ai-egress-apply     # 各 job の bullfrog の with: へ反映
make ai-egress-check
```

It also fails on the Terraform side — there is no `type` for a resource / data source type a declared root started using,
the job's allowlist does not hold the destination of a `type`, or no root names a job that allows the destination of a `type`.
**`make egress-apply` does not fix this.** Add the `type` / the class's destination / the `root` in `.github/egress.toml`
(the procedure is in the runner containment section, `## ランナーの封じ込め`, of `.github/workflows/README.md`).

When several jobs need the same host, do not repeat `extra`. **Create a class** — the README of `.github/egress.toml`
owns that rule.

## 6. A cooldown gate rejects the version you just declared

`tool-cooldown` / `go-cooldown` do not adopt a freshly published version. **This is not a false positive.**

The window is decided by the **backend**, not the tool — 14 days through GitHub Releases, 7 days through package
registries. Language runtimes (the `core:` backend) are excluded as an accepted risk.

| Option | When |
| --- | --- |
| **Wait until the window passes** | The default. Add nothing |
| **Declare the version one older** | When the reason to upgrade is "because it is the latest" |
| Write a bypass | Only when you can write a reason and an expiry (`.github/*-bypass.toml`) |

**Do not suppress what you cannot write a reason for. Fix the value itself** (ADR-0501 decision 13). A bypass fails the gate
when it is expired, longer than three months, or matches nothing, so an expired bypass never
keeps letting things through (ADR-0702 decision 18).

## 7. A pin check fails for a reason other than drift

`pin-actions-check` / `pin-images-check` / `pin-runners-check` are all fail-closed and
fail on conditions broader than drift. **All of them are problems in the repository's state**, not upstream problems.

| Failure | Meaning | Fix |
| --- | --- | --- |
| An unparsable line in the lockfile | A line that is not `"key" = "<40-hex>"`, not blank, and not a comment | `make pin-actions-resolve`, or delete the line |
| A duplicate key in the lockfile | Leftover from resolving a merge conflict mechanically | Same as above |
| An unreferenced entry in the lockfile | Left behind when a workflow was deleted. The lockfile stops reflecting reality | Same as above |
| A `uses:` that cannot be parsed as a pin target | Flow mapping / quoted key / block scalar / alias. **It cannot be rewritten, so it is not pinned** | Rewrite it in plain block style. **Do not suppress it** |
| `未登録` (images) | An image not in the lockfile appeared in `FROM` / `image:` | `make pin-images-resolve` |

`pin-runners-check` writes no lockfile, so it has no equivalent of `resolve`. Its guidance for an unparsable
line is only "delete the line". Its failures are also its own: it inspects both the declaration and `runs-on:`.

| Failure | Meaning | Fix |
| --- | --- | --- |
| Zero declarations | `.github/runners-pin.toml` is empty, or every line is a comment | Write the pin targets. **Do not let an empty declaration pass everything** |
| Zero `runs-on:` | None of the scanned workflows has `runs-on:` | A marker that the scan scope is broken. Check directly under `.github/workflows` |
| An unreadable `runs-on:` | A list / `group:` / `${{ }}` / an alternative key spelling (`runs-on : x`, `"runs-on": x`, flow mapping) | Rewrite it as a plain `runs-on: <label>`. **Do not suppress it** |
| The pin target is another declaration's key | Self-mapping, chaining, or a typo in the value. A floating label enters the set of pin targets | Fix the declaration. A pin target must be terminal |
| A declaration that matches no `runs-on:` | A declaration that lost its target. It reads as pinning something and pins nothing | Delete that pair |

When `resolve` says `既存ピンを維持`, it is a marker that the cooldown worked, not a failure (§6).

**If the SHA of an exact tag has moved, that is an incident, not a refresh.** Stop, and do not `apply`.

## 8. `versions-check` fails

`[tools]` in `mise.toml` (the canonical) and the places that copy it have drifted apart.

```sh
make ai-versions-apply
```

**Do not put the list of copy destinations here.** The mapping is owned by `rules()` in `scripts/toolchain/versions/main.go`,
and the readable explanation is owned by the `versions/` row of [`scripts/README.md`](../../../scripts/README.md)
(ADR-0701 decision 1). If it were copied here, the next time a copy destination is added only this section would stay stale —
and that actually happened.

**The output names only the file.**

```text
❌ 版の写しが宣言からずれています: Dockerfile（make versions-apply で反映）
```

One file holds several copies, so **you cannot tell from the output which copy drifted.**
Running `make ai-versions-apply` and reading `git diff` is faster.

When the shape is broken (the match count is wrong, or the declared version does not look like a version), the label and path are printed.

```text
go の照合値 (docker/tools/Dockerfile): 一致が 0 件、期待は 1 件
```

`apply` does not fix this one. **Either the copy disappeared, or the mapping does not know that shape**,
and `rules()` needs updating.

**The image build passes even when versions drift.** It fails only when you use a feature the drifted version lacks.
That is why this check is needed — without it, green cannot tell "drifted" from "aligned".
The match count is checked **strictly** for the same reason: it fails both when a copy is added and when one is removed.

## 9. pre-push `secret-scan` reports a secret you did not add

The scan target is the commit range about to be pushed, not the working tree. If you have pulled in someone else's commits,
they are in the range too.

**When a credential is found mixed into the commits, the first move is to revoke it, not to remove it from history**
(ADR-0302 decisions 11-12). If it has already been pushed, rewriting history cannot undo the fact of the leak.

If it is a false positive, put it in the detecting tool's suppression — `.gitleaksignore` / `.gitleaks.toml` for gitleaks,
`.trufflehog-exclude-paths*.txt` for trufflehog (ADR-0302 decision 9). **Do not add what you cannot write a reason for.**

## 10. You cannot read the hook summary

The summary of `lefthook run pre-commit --force` lists each command with `✔️` or `🥊`.
**`🥊` is a failure** — the same emoji also appears in the banner, so do not confuse the two.

```sh
lefthook run pre-commit --force; echo "EXIT=$?"
```

**Piping loses the exit code.** With `| tail`, you get `tail`'s result, so
judge by the summary symbols, or by the exit code without a pipe.

`--force` is needed because, when everything is committed and the working tree is clean, a bare `lefthook run pre-commit`
skips every command with "no target files".

Hooks are designed on the premise that they get bypassed with `--no-verify` (ADR-0501 decision 26). **CI is the authority.**
Do not create a check that holds only in a hook.

## 11. `adr-lint` fails

It runs exactly the items ADR-0001 lists as its own verification method. A common cause is **stopping a renumbering
halfway** — decision 7 requires updating file names, headings, indexes, cross-references, and references from outside ADRs
**in the same change**. Fix only one side and two files claim the same number.

Searching for `ADR-\d{4}` with `\b` **does not match right after Japanese text** (`て` and `A` are both `\w`, so no boundary
forms). Use `ADR-(\d{4})(?!\d)`.

## 12. It passes locally but fails in CI (or the reverse)

**A check is defined in one place only** (ADR-0503 decision 8). The cause of a mismatch is not the definition. It is one of the following.

| Cause | How to tell |
| --- | --- |
| Execution environment (`RUNNER_MODE`) | Local defaults to container, CI uses host. `mise.toml` decides tool versions in both, so **a version drift is the §8 symptom** |
| Hook glob | A change that does not match `glob` in `.lefthook.yaml` does not fire locally. CI does match it |
| Base resolution | `make base-branch` reads the actual state of `origin`. If your local `origin/*` is stale, run `git fetch` |
| Findings outside what you touched | cooldown / pin / egress fail even on inherited state (§6, §7). **Do not hold a PR hostage to findings the change did not bring in** (ADR-0603 decision 11), so if the failing check is not required, it is not blocking the merge |

**Read CI results from the log of the failed step.** Pulling the whole run's log mixes in a large amount of output
unrelated to the failure.

## Constraints

- ❌ Invent a procedure not in the index. **Its absence is a finding** (go to `$how-to` / `$repo-truth`)
- ❌ Run an operation that cannot be undone — force push, rebase, push after amend, checkout of a protected
  branch, apply to a real environment (`AGENTS.md` *Trip-wires* 7, 8)
- ❌ Report a gate's verdict through a filter that drops lines or counts
- ❌ Add a suppression you cannot write a reason for (ADR-0501 decision 13)
- ✅ Before a destructive step, say what will be lost and wait
- ✅ When a check says "no findings", confirm the **evidence that it looked** (count, exit code)
- ✅ Answer in Japanese
