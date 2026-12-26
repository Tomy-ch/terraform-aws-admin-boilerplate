---
name: dep-vuln-upgrade
description: >-
  Patch the specific Go modules a security advisory names, in `scripts/go.mod` — targeting only the named packages rather than a blanket refresh, including indirect modules, and handing every entry the cooldown catches to `/supply-chain-triage`. Use it whenever the user pastes a vulnerability report — Trivy (`make trivy-fs`), govulncheck (`make govulncheck`), a pull-request dependency check, Dependabot, or a hand-written list of "package current → fixed (CVE)" lines — and wants those exact modules bumped to a fixed version. Safe patches are applied; only major-version bumps and deliberate cooldown overrides are asked about. Do NOT use it for a routine "bump everything" audit (`/tools-upgrade` owns `mise.toml`), to upgrade the Go runtime (`/go-upgrade`), to re-pin a GitHub Action or a Docker image (`/actions-pin`, `/images-pin`), or for a general dependency refresh with no advisory behind it (`go -C scripts get -u ./...`).
---

# Advisory-driven Dependency Patch

Raise only the modules an advisory **names**, up to the fixed version.

**This skill handles exactly one dependency resolution system** — the Go modules in `scripts/go.mod`.
Terraform provider versions are a separate surface, but they belong to `.terraform.lock.hcl` and are not
the target of this skill.

## Where advisories come from

| Source | What it reports |
| --- | --- |
| `make trivy-fs` | Known vulnerabilities in dependencies. It runs with **`--ignore-unfixed`**, so only those that have a fixed version |
| `make trivy-fs-release` | Also includes those with no fixed version. The release promotion gate |
| `make govulncheck` | Only known vulnerabilities that a call path in the `scripts/` code reaches. Report only |
| The `dependency-review` job | Dependency changes a PR brings in <!-- github-code-security:line --> |
| A hand-written list | Lines of the form "package current → fixed (CVE)" |

**When `trivy-fs` says "no findings", confirm the evidence that it looked.** If it fails with FATAL because it
could not fetch the vulnerability DB, reading only the bottom of the log still looks like "no findings" — this
has happened (`repo-ops` §4).

## When to Use

- An advisory names a direct or indirect module in `scripts/go.mod` and a minimal version bump is needed

Do NOT use it for:

- A general dependency refresh with no advisory — `go -C scripts get -u ./...` and `make go-tidy-check`
- Tools in `mise.toml` — `/tools-upgrade`
- The Go runtime — `/go-upgrade`
- GitHub Actions / Docker images — `/actions-pin` / `/images-pin`
- **Malware scanning of first-party code** — this skill looks only at dependencies

## What you may change

- `scripts/go.mod` / `scripts/go.sum` — only the modules the advisory names
- `.github/go-cooldown-bypass.toml` — only when you can write the reason and the expiry date (ADR-0702 decision 18)
- `.trivyignore.yaml` — **suppression is the last resort**. Do not suppress what you cannot give a reason for; fix the value instead

**Not lifted**: `AGENTS.md` / `LICENSE` / the bodies of Accepted ADRs, generated output (*Trip-wires* 4).

## Steps

### 1. Normalize the advisory into a list of names and fixed versions

Turn each line into `module / current version / fixed version / advisory ID`. **Distinguish direct from indirect.**

```sh
go -C scripts list -m -f '{{.Path}} {{.Version}} {{if .Indirect}}(indirect){{end}}' all | grep <module>
go -C scripts mod why -m <module>     # なぜ木に在るのか
```

If `mod why` answers that nothing requires it, that branch disappears under `go mod tidy`. Confirm this before
bumping — **bumping a dependency that will disappear only gets caught needlessly by the window of the target version.**

### 2. Decide how to bump

| Position | Move |
| --- | --- |
| Direct dependency | `go -C scripts get <module>@<fixed>` |
| Indirect dependency, and the direct parent does not require a newer version | `go -C scripts get <module>@<fixed>` bumps it and keeps it indirect |
| Indirect dependency, and the parent needs a bump | **Bumping the parent is a separate decision** — it drags in things the advisory did not name, so ask with `AskUserQuestion` |
| Crosses a major version | **Always ask.** The import path changes, so it comes with code changes |

### 3. Apply

```sh
go -C scripts get <module>@<fixed>
go -C scripts mod tidy
```

**Bump only what is named.** Do not mix in `go get -u ./...` — when something fails, you can no longer tell
whether the advisory's fix or the collateral update caused it.

### 4. Take the cooldown verdict

```sh
make ai-go-cooldown-gate BASE=origin/$(make -s base-branch)
```

The window is 7 days (because a published version is immutable). **If it catches something, it is working correctly.**

| Move | Condition |
| --- | --- |
| Wait until the window opens | The default. **But waiting also means staying vulnerable** |
| Gather evidence with `/supply-chain-triage` | The fix exists only in a new version and you cannot wait |
| Write a bypass | After seeing the triage verdict, when you can write the reason and the expiry date |

**Return this decision to the user.** Weighing the severity of a vulnerability against supply-chain risk is a
design decision, and constraint 2 of `AGENTS.md` requires a human gate for it.

### 5. Verify

Run one scanner, once, and confirm that it **no longer reports** the advisory: `govulncheck` when the advisory came from it, and
`trivy-fs` for every other source. Both can exit 0 with findings, so look for the advisory ID or its CVE number in the output. Neither is a required
check, so a green CI does not show this. If you have no output from before the bump
in which the same scanner reported the ID, its silence proves nothing: report 「修正は未確認」 and say which output is missing.

```sh
make trivy-fs       # govulncheck が出した勧告なら make govulncheck
```

If the report does not go away, either the version you bumped to
is not the fixed version, or an old version remains through another path (`go -C scripts mod graph | grep <module>`).

`go-tidy-check`, `go-test` and `go-lint` are left to CI (*Commands to use* in `AGENTS.md` decides whether to run a check locally). Report them as
「CI で確かめる」.

### 6. Report

The modules and versions you bumped, the advisory IDs, the scanner's output before and after, the checks left to CI, what the cooldown deferred and
the date its window opens, and, if you dragged in a parent, the reason. **Do not commit or push.**

## Notes

- **Do not bump what the advisory does not name.** "While I'm at it" breaks isolating the cause when something fails.
- **Vulnerabilities with no fixed version** hide behind the `--ignore-unfixed` of `trivy-fs`. `make trivy-fs-release`
  looks at them too — it is the release promotion gate.
- An addition to `.trivyignore.yaml` is a **new suppression**, which is a stop point in `AGENTS.md`
  (ADR-0501 decision 13). If you cannot write the reason, the impact and the condition for withdrawal, do not suppress.
- This skill does not push.

## Checklist

- [ ] Normalized the advisory into a list of `module / current / fixed / advisory ID`
- [ ] Confirmed whether each module is direct or indirect, and, with `mod why`, why it is in the tree
- [ ] Bumped **only what is named** (did not mix in `go get -u ./...`)
- [ ] Confirmed bumps that cross a major version or drag in a parent with `AskUserQuestion`
- [ ] Ran `make ai-go-cooldown-gate`, and returned the decision to the user if it caught something
- [ ] Ran one scanner after the bump and reported its output as is
- [ ] For each advisory you were given, reported one result: gone (the same scanner reported it before the bump and no longer does), still reported,
      or 「修正は未確認」 with the missing output
- [ ] Reported `go-tidy-check` / `go-test` / `go-lint` as 「CI で確かめる」
- [ ] If a suppression was added, wrote the reason, the impact and the condition for withdrawal
- [ ] Did not commit / push
