---
name: sync-ai
description: >-
  Port skills and agent roles between Claude Code (`.claude/skills/<name>/`, `.claude/agents/<name>.md`) and
  Codex CLI (`.codex/skills/<name>/`, `.codex/agents/<name>.toml`) as a one-way semantic port, never a raw copy —
  one side is authoritative for the run, a transfer contract is written under `tmp/`, and the receiving side
  authors the target in its own idioms: `/manage-skill` for Claude, a headless Codex started by
  `make sync-ai-handoff` for Codex. Several units may travel in one contract to save Codex runs. Use it after
  creating or materially changing a skill or agent role that is not Claude-only (`/manage-skill` calls for it), and
  on 「Codex に移して」「Codex 側と揃えて」「sync-ai」. Do NOT use it for code or documentation sync, for automatic
  two-way merges, or to install `codex`.
---

# Sync AI

Align skills and roles as a **one-way semantic port**, not a copy of directories. The source is authoritative
for that run only, and each receiving side keeps its own environment's idioms. **Neither side
writes the other's directory** — a port that bypasses the receiving side puts a file in the right place in the wrong idiom. This
skill's job is to prevent that.

[`.codex/README.md`](../../../.codex/README.md) owns why this is not a copy and what is checked.

## Contract

| | |
| --- | --- |
| **Owns** | Fixing the units and direction to port, writing the transfer contract, handing off to the receiving side, reconciling the result |
| **Never** | Writing the other environment's directory itself / automatic two-way merges / installing `codex` |
| **Starts when** | A skill or role that is not Claude-only has been added, or its contents have changed |
| **Stops when** | Both sides have changed at the same time, and a human must decide which one is authoritative |

## What this skill does not reach

Write whichever of these apply in every report.

- **It cannot be started from Codex.** Handoff runs only Claude → Codex (`make sync-ai-handoff`).
  Codex → Claude happens by a Claude session reading the Codex side as the source.
- **Nothing in this repository installs `codex`.** If it is not on PATH, the handoff stops with exit 4,
  and you report that as a finding (*Introducing tools* in AGENTS.md).
- **The correspondence of the bodies is not checked.** `make skill-lint` checks only that both sides exist and that references exist.

## Step 0. Fix the units and direction

Confirm the units (skills or roles, one or more) and the direction with `AskUserQuestion`. If the arguments carry a value, do not adopt it silently;
put it first as the recommended option.

```text
移す元: .claude/skills/<name>/ → 受け取る側: .codex/skills/<name>/
移す元: .claude/agents/<name>.md → 受け取る側: .codex/agents/<name>.toml
移す元: .codex/skills/<name>/ → 受け取る側: .claude/skills/<name>/
```

Do not infer the direction from file modification times. If both sides have changed since the last alignment, stop and ask which one is authoritative.

Read the whole source unit — `SKILL.md`, `agents/openai.yaml`, `references/`, `prompts/`, `scripts/`.
If the receiving side exists, read it too. Do not read the Japanese translations (`SKILL.ja.md` and other `*.ja.md`; ADR-0701 decision 7) —
what is ported is the canonical, and the receiving side produces its translation from its own canonical.

**You may bundle units.** Each handoff to Codex costs money. Put units with the same direction in one contract,
with a section per unit.

## Step 1. Write the transfer contract

For each unit, extract the purpose, when it starts and when it does not, inputs, approvals, side effects, verification, and bundled resources,
and sort each into **port / re-express / drop**. Re-express mechanisms instead of copying them — Claude's
`AskUserQuestion`, `Agent` (subagent types and model selection) and `Skill` do not go to Codex as they are.
Do not write Codex mechanisms in Claude's style either.

- Among the bundled resources, those both environments use the same way (viewpoint definitions, reference tables) are not copied;
  have the receiving side point by path to the `.claude/skills/<name>/` side. A copy would be a second definition.
- Write the conventions the receiving side follows (language, frontmatter keys, file layout) into the contract. A Codex skill is
  a pair of `SKILL.md` (with `name` and `description` frontmatter) and `agents/openai.yaml`.
- Include the translation in the unit being ported. The receiving side produces the Japanese translation `SKILL.ja.md` (and for the Markdown in `references/` and
  `prompts/` too) from the canonical (English) it wrote, in the same run, in the form `make doc-pair-lint` checks in CI. `.claude/skills/canonicalize-doc/SKILL.md` owns the form of a translation (the leading note, no
  frontmatter). Write that path in the contract; do not copy the rules.
- A role (`.codex/agents/<name>.toml`) has `name`, `description` and `developer_instructions`.
- When the source needs only a diff (an update to a unit that was already aligned), pass both the diff and the full text of the source —
  if the receiving side has already drifted, the diff alone does not fix it.

Write the contract to `tmp/skills/sync-ai/<name>-contract.md`. This file is the only file this skill writes.

A contract for Codex goes to a recipient that **cannot ask anything**. Settle in the contract every question the recipient is likely to ask, or
state explicitly that the recipient decides it. Resolve ambiguity here with the user.

## Step 2. Hand off to the receiving side

**When Claude is the receiving side** (`.claude/skills/<name>/`), start `/manage-skill` with the contract attached.

**When Codex is the receiving side**, confirm with `AskUserQuestion` before starting — it writes to the working tree and runs another
agent that costs money. Then:

```sh
make sync-ai-handoff CONTRACT=tmp/skills/sync-ai/<name>-contract.md TARGETS=".codex/skills/<name> .codex/agents/<name>.toml"
```

`scripts/agent/sync-ai/` owns the shape of the launch (sandbox, writable paths, preamble, lease) in one place. Read it before
changing flags. **The lease, not the preamble, stops recursion** — even if the recipient tries to hand off
again, the lease is held, so it is refused.

| exit | Meaning | What to do |
| --- | --- | --- |
| 0 | Codex finished, and one of the targets changed | Go to Step 3 |
| 2 | The contract is missing or unreadable, or an argument is wrong | Fix the path |
| 3 | The lease is held | Either a recursion attempt (the guard worked) or a previous run was killed. Check the one the output names |
| 4 | `codex` is not on PATH | Stop and report it as a finding. Do not install it |
| 5 | Codex succeeded, but none of the targets changed | Report the output as is |
| 6 | Something outside the targets changed (a file `.gitignore` does not ignore). The changes are not reverted and remain in the working tree | Report the files the output names as is, and revert them in Step 3 |
| 7 | Codex was stopped after `-timeout` passed | Report the output as is |
| 8 | Codex itself failed (Codex's exit code is in stderr) | Report the output as is |
| 1 | Any other failure (including Codex stopped on receiving a signal) | Report the output as is |

Do not delete the source. Do not commit. Do not change other skills.

## Step 3. Verify and report

The recipient's summary is a claim, not evidence. Judge by reading `git status` and `git diff` of the target directories.
Suspect first **a handoff that says it succeeded but wrote nothing**.

On exit 6, `scripts/agent/sync-ai/` does not revert the changes outside the targets. The changes remain in the working tree. Check the files the output names with
`git status` and `git diff` of the whole working tree, and a human reverts them. Until they are reverted, do not run the next handoff or
commit in that working tree.

- Is the source's behavior preserved, and does the receiving side use only mechanisms its own environment has?
- `skill-lint` and `doc-pair-lint` are left to CI (*Commands to use* in `AGENTS.md` decides whether to run a check locally). Report them as 「CI で確かめる」.
- Even if the recipient asks for a sync in the opposite direction, **do not start it in this run.** Confirm with the user — a round trip
  you started yourself is, from the inside, indistinguishable from the first iteration of a loop.

Report in Japanese: the direction, the source commit or diff base, the port / re-express / drop decisions, the changed
files, intents the receiving side could not express, and the "does not reach" items that applied.

## What you may change

This skill itself writes only `tmp/skills/sync-ai/`. The recipient (`/manage-skill`, or the Codex started by `scripts/agent/sync-ai/`)
writes the receiving side's directory. `AGENTS.md`, the bodies of Accepted ADRs and
`LICENSE` stay protected at every stage.
