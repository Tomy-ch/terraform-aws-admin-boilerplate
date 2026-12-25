# Codex operations

This document holds the execution details that apply only to Codex CLI. [AGENTS.md](AGENTS.md) owns the repository
conventions; this document only supplements them and does not override them. Where the two disagree, AGENTS.md wins.
[.codex/README.md](.codex/README.md) owns where the settings live and where they come from.

## Getting started

- Before working, run `git fetch origin` and cut a working branch from the release line that `make -s base-branch` answers.
  Do not work directly on a release line or a deploy branch.
- Work in a worktree under `.codex/worktrees/<name>/`. If a worktree is already assigned, continue there.
- For an operation that has a skill owning its procedure, use the skill (AGENTS.md *Working procedure* 6). Commits use
  `$commit`, creating and updating Pull Requests uses `$submit-pr`, and reviews use `$impl-review` and `$test-review`.

## What you may and may not do

- Within the scope of the request, proceed without asking one by one for work inside the repository that can be undone
  (reading, writing, generating, formatting, checking, committing, an ordinary push to the working branch, creating a
  Pull Request). Continue until the request's completion conditions are met; do not stop at an intermediate step.
- Stop and return to a human only at the list in AGENTS.md *Where you may stop*.
- Do not touch real environments (AWS, GitHub settings, secrets). `.codex/rules/` stops, in their common spellings, the
  matching `make` entry points, `terraform` writes, `aws`, and `gh` settings, secrets, merges, workflow dispatches, API
  writes, release publishing, closing PRs, and reviews.
  The rules are a guard against accidents, not a guarantee. Some spellings are not stopped (`.codex/README.md`), and
  the rules letting something through is no ground for doing it. The canonical source of the rules is AGENTS.md.
- Do not delete. If a file should be removed, report it with the reason.
- Do not install tools (AGENTS.md *Introducing tools*). Report a missing tool.

## Checks

- Do not run the whole lint and test suite locally. Run locally only the checks that correspond to what you changed, and
  let the Pull Request CI judge the whole.
- Before pushing, run `make secret-scan trufflehog-scan RUNNER_MODE=host`.

## Secrets

- `tmp/` is gitignored and can hold unmasked values such as plan output and logs. Do not copy its contents into a Pull
  Request, an issue, a commit message, or an external tool.
- Credential environment variables are removed (`shell_environment_policy` in `.codex/config.toml`). Credential files
  (`~/.aws/`, `~/.config/gh/`, and so on) remain readable, but do not read them. Do not send values outside.

## When called as a read-only stage

When `/impl-review`, `/test-review`, or `/impl-issue` calls Codex read-only through `codex exec`, follow the rules of the
instructions passed in (read only; read only the specified tree and diff). The "What you may and may not do" section
of this document does not apply. The canonical procedure is `.claude/skills/impl-review/references/codex-run.md`.
