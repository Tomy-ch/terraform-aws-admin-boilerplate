---
name: manage-skill
description: >-
  Create, update, evaluate, and optimize skills under this repository's `.claude/skills/`, wrapping Anthropic's official `skill-creator` methodology and layering this repo's conventions on top. This is the single entry point for ANY change to an existing skill under `.claude/skills/`; ALWAYS use it before hand-editing a `SKILL.md`. Use this WHENEVER the user wants to update / modify / change / edit / fix / improve / refactor / rename / extend / adjust / tune an existing skill — its steps, `description`, frontmatter, or behavior — or to build a new skill, author/scaffold a `/<name>` command, turn a repeated workflow into a skill, tune a skill's triggering description, compress descriptions that have grown into restatements of the body, normalize ones that have gone stale against it, or run evals/benchmarks on a skill — even if they don't say the word "skill-creator". Japanese triggers also apply, e.g. 「スキルを更新したい」「スキルを修正して」「このスキルの手順 / description / 挙動を変えて」「description が長い / 古い」. Do NOT use it for editing canonical docs (`docs/**`, `README.md`), other AI-tool configs (`.cursor/`, `.gemini/`, Copilot), or generated content.
argument-hint: '[skill-name] [--update|--new|--optimize]'
allowed-tools: Bash(ls:*), Bash(make ai-md-lint:*), Bash(make help:*), Read, Write, Edit, Glob, Grep, AskUserQuestion, Skill, Agent
---

# Manage Skill

You have been invoked via `/manage-skill`. Argument string: `$ARGUMENTS`.

This skill authors and maintains skills under `.claude/skills/` for **this** repository. It is a
thin wrapper: the *methodology* (draft → test → review → improve → optionally optimize the
description) comes from Anthropic's official `skill-creator` skill, and this file layers the
repository's own conventions on top so the produced skill fits in alongside `commit`, `repo-ops`,
`impl-review`, and the rest.

## When to Use

Use this skill when the user wants to:

- Create a brand-new skill / `/<name>` command, or turn a repeated workflow from the current
  conversation into one.
- Update, modify, improve, refactor, rename, extend, or fix an existing skill under
  `.claude/skills/` — this is the entry point for any such change, used before hand-editing a
  `SKILL.md`.
- Optimize a skill's `description` for better triggering, compress one that has grown into a
  restatement of the body, or normalize one that has gone stale against it.
- Run evals/benchmarks on a skill.

Do NOT use it for:

- Editing canonical documents (`docs/**`, `README.md`, ADRs) — ownership is held by
  [ADR-0701](../../../docs/adr/0701-documentation-ownership-and-language.md) decision 2, and
  the bodies of Accepted ADRs are guarded by *Protected documents* in `AGENTS.md`.
- Other AI tools' configuration (.cursor/, .gemini/, .github/copilot-instructions.md) — outside
  the scope of `AGENTS.md` *Protection of agent configuration files*.

## Scope note (AGENTS.md)

`AGENTS.md` places `.claude/**` on the "do not touch without instruction" side. **Invoking this skill is
that explicit instruction** — limited to `.claude/skills/**`, and only for the duration of this run. The paths
`AGENTS.md` protects stay protected here: do not touch `AGENTS.md` itself, the bodies of Accepted ADRs, `LICENSE`,
or generated artifacts (terraform-docs generated regions, `.terraform.lock.hcl`, `*-pin.toml`, inline blocks
in workflows).

## Step 0 — Load the official methodology (do this first)

The official `skill-creator` is the canonical source for the *how*. This repository **does not declare the
plugin**, so first confirm by path that it exists.

```bash
ls ~/.claude/plugins/marketplaces/*/plugins/skill-creator/skills/skill-creator/SKILL.md
```

If it is found, read that `SKILL.md` in full. Everything it says under **Creating a skill** /
**Running and evaluating test cases** / **Improving the skill** / **Description Optimization** / blind
comparison / packaging applies as is. Use its bundled files from that directory **as they are** (do not
reimplement them):

- `scripts/` — `aggregate_benchmark`, `run_loop` (description optimization), `package_skill`, and others.
- `eval-viewer/generate_review.py` — the review viewer. Do not hand-write the HTML.
- `agents/` (`grader.md` / `comparator.md` / `analyzer.md`) and `references/schemas.md`.

**If it is not found, do not install it.** `AGENTS.md` *Introducing tools* says "do not install on your own
judgment", and installing the plugin counts as installing an agent integration (it writes project-wide
instruction files). Its absence is a **finding to report** to the user. Then ask whether to continue with the
summarized methodology (draft → test → review → improve). **Do not write "followed the official procedure"** —
you cannot follow what you could not read.

## The repository overlay (this is what the wrapper adds)

Follow the official procedure, and where it conflicts, this overlay wins. A skill that does not follow it does
not fit this repository.

### 1. Placement and structure

- A new skill goes in `.claude/skills/<name>/SKILL.md`. `<name>` is kebab-case and matches the `name:`
  frontmatter. **Look at the neighbors first** — check the shape of `commit` / `repo-ops` / `how-to` /
  `tool-map` / `impl-review`, and prefer editing or extending an existing skill over adding a near duplicate.
- Bundled files (`scripts/` / `references/` / `assets/`) follow the official layout. Keep `SKILL.md` to about
  500 lines, and move detail out to `references/` and point to it explicitly.

### 2. Frontmatter conventions (match the existing skills)

- `name`: kebab-case, identical to the directory name.
- `description`: **one dense paragraph**, in English. Follow the official "pushy" triggering guidance (what it
  does, concretely when to use it, and **when not to use it**, with the names of the sibling skills that own
  those subjects). Match the density and tone of the `commit` / `repo-ops` descriptions.
- **The admission criterion for `description` is "the decision to invoke", not "coverage".** Every skill's
  `description` is loaded at the start of every session, whether or not the skill is invoked. So a line earns
  its place only when **it helps decide whether to invoke this skill**. Five things may go in: what it does,
  when to use it (including Japanese trigger phrases), when not to use it and who owns that instead,
  preconditions the caller must already meet, and flags the user is likely to name. Everything else goes in
  the body — the body costs nothing until the skill actually runs. That means internal mechanisms (subagent
  names, default models, fan-out shape, stage layout), the rules it enforces, the commands it uses to verify,
  the output format, and the reasoning behind them.
- **Before removing a line from `description`, confirm that the body already holds it.** The two drift apart
  precisely when a fact is written in only one of them. A removal meant as a move becomes a silent loss of an
  instruction.
- **Fix a rotten `description` whenever you touch that skill** — it is the only part not read while the skill
  runs, so a lie in it breaks nothing and no gate catches it. Sibling skills, lenses, modes, flags, paths it
  names — check them against the body and fix them in the same edit. Do not split it into a separate task.
- The two rules above **also work as a sweep** — you may run them with the same criteria across all of
  `.claude/skills/*/SKILL.md`.
- Optional: `argument-hint` and `allowed-tools` (for a slash command that takes arguments or uses a fixed set
  of tools; `commit` is the model). Do not add them when they are not needed.

### 3. Language rules

- Write the body of a new `SKILL.md` in English (see the pair rule below). Skills not yet paired (those in the
  untranslated grace of the doc-pair declaration) mix English and Japanese, but **do not translate them fully
  as a side effect of an edit** — move them to the English canonical area by area with the `migrate` direction
  of `/canonicalize-doc`.
- The skill's *runtime behavior*, however, follows
  [ADR-0701](../../../docs/adr/0701-documentation-ownership-and-language.md) decisions 6-11: the user-facing
  output the skill produces outside documents (responses, code comments, the `description` of `variable` /
  `output`, commit messages, Pull Requests) is in **Japanese**, and documents are a pair of an English
  canonical and a Japanese translation. When you write a skill, bake that requirement into its instructions.
- **`SKILL.md` is the English canonical, with the Japanese translation `SKILL.ja.md` beside it** (ADR-0701
  decisions 6 and 7). A change that adds or changes a skill runs `/canonicalize-doc` in the same change to sync
  the translation. The translation has no frontmatter. A change that edits a skill still in the untranslated
  grace and not yet paired, however, does not create a translation (pairing is done by the area-wide
  `migrate`). Markdown under `references/` and `prompts/` is paired the same way.

### 4. Do not name what does not exist

This is the most common way a skill breaks in this repository. **A skill is prose with no check, and nothing
turns red when something it names disappears.**

- **Write only `make` targets that appear in `make help`.** Writing a target that does not exist cannot be told
  apart from lying (`how-to` holds the same discipline). What is not wired is held by `AGENTS.md`
  *Current wiring state*. **Point there instead of copying it into the skill** — a copy does not move as the
  wiring progresses.
- **Do not point with `/<name>` at a skill not in `.claude/skills/`.** When an import or a new skill adds a
  skill, add the reference **in that same round**.
- **Do not write about a tool that is not wired as if it exists** (ADR-0701 decision 13).
- **Open ADR numbers and decision numbers before citing them.** A number is an order, not an identity, and can
  be compacted (ADR-0001 decisions 5-9).

On every creation and update, what you named is confirmed **by machine**. Rereading does not find it. CI runs both checks
(*Commands to use* in `AGENTS.md` decides whether to run a check locally).

- `make skill-lint` — `make` targets / `/<skill>` / paths. It looks at what Markdown under
  `.claude/skills/**` names in inline code spans. It does not look inside fences, because those are examples.
- `make adr-lint` — ADR numbers and slugs. It also looks at path-form links pointing in from **outside**
  `docs/adr/`.

Report both as 「CI で確かめる」 until CI has reported, and read the result there. Do not write "it seems to have passed".

**There is no suppression mechanism.** There is no marker that silences the check per line, and no outlet that
lets a failing line pass. Sentences that need to mention something nonexistent are not rare
— "this target looks like it should exist but does not", a list that names other AI tools' configuration as out
of scope, a word that means slash commands in general rather than a specific skill. **Write such subjects
without a code span.**

```text
悪い: `make terraform-test` は存在しない   ← 検査は名指しと読む。文意は読めない
良い: make terraform-test は存在しない
```

There is no outlet because **suppressions pile up**. When the target disappears the marker stays, nothing turns
red, and nobody notices. A rule with no outlet is the one that gets kept.

**A fence is not an outlet; it is where examples go.** To show a command in the shape of a command, wrap it in a
fence (```). The inside of a fence is not checked — what is there is an example, not a reference, and this
distinction is the very design `lib/mdscan` holds.
**Writing it with backticks alone, without a fence, is exactly the failure `how-to` warns about** — a plausible
command cannot be told apart from a recorded one.

### 5. Eval artifacts stay out of version control

The official procedure writes iteration and eval directories, benchmarks, and viewer output into
`<skill-name>-workspace/`. Placed beside the skill, they land inside the tracked `.claude/skills/**`.
**Override the location**: put them under the gitignored `tmp/` (for example
`tmp/skills/manage-skill/<skill-name>-workspace/`). Do not commit eval run results, benchmarks, feedback JSON,
or viewer HTML.

### 6. Reuse repo patterns when they fit the skill's shape

- To run read-only analysis in parallel per lens, copy the **integrator + subagent** shape (`impl-review` /
  `test-review` start `adversarial-reviewer` in parallel, verify with `review-verifier`, and the integrator
  assembles the report in a single thread). Before creating a new agent type, check whether an existing one
  (`adversarial-reviewer` / `review-verifier` / `comment-reviewer` / `arch-verifier` / `impl-verifier`) is
  enough.
- To branch a deterministic multi-stage flow on the user's choice, use `AskUserQuestion`, not free text
  (`commit` / `submit-pr` are the models).
- **Read canonical sources at runtime** — the Test Strategy section of `scripts/README.md`,
  `docs/adr/README.md`, `usecases/<use-case>/README.md`. Do not copy rules into the skill. The moment you copy
  them, the canonical can move and the copy will not.

## Creating a new skill

Run the official **Creating a skill** flow (Capture Intent → Interview → Write SKILL.md → Test Cases), then
apply the overlay — placement, frontmatter and description density, the eval workspace under `tmp/`, and the
§4 sweep.

## Updating an existing skill

- Fix which skill it is (`.claude/skills/<name>/`). Do not change `name` or the directory.
- Unlike an installed plugin's skill, a repository skill can be written in place — no step of copying it to a
  temporary directory is needed.
- As the eval baseline, snapshot the skill before editing into `tmp/`, as the official procedure does.
- After editing, account for the §4 sweep (CI runs it). **Check the description against the body and fix it** (§2).

## Run it once on a real problem before calling it done

A skill is a set of instructions, and its author is the one reader who cannot audit it — the author carries in
their head the context the instructions leave out, so they fill the gaps while reading and never see the gaps
themselves. Rereading the draft or sending it to review does not surface the failures this step catches.

Take one **real problem whose answer you do not yet know**, and run it through the skill without skipping
steps. Not knowing the answer is what makes it work — on a problem you know, you complete the run from memory,
and the missing fields never announce themselves.

Then record **every place where you wrote something the contract has no field for**, and **every place the
contract required something you could not write**. Those are the defects. None of them is visible while
reading:

- A required verdict exists, but there is no place to put its basis, and the run invented a field
- For some state (`UNDEFINED`), there is no rule for what the adjacent field should say
- An execution mode drops one axis from the analysis, but there is no place to say that axis was dropped

**When the same shape of gap appears in several skills, align the fields instead of patching each one.** A
recurring gap is a missing convention. Fix it three ways and you get three contracts that cannot be read as one
family.

This verifies the skill, not the quality of its output. The latter is what the official eval loop measures, and
the two answer different questions.

## Evaluating / optimizing

Use the official test-run / benchmark / viewer / **Description Optimization** flow as is.
Replace only two things: the workspace goes under `tmp/` (§5), and the model ID passed to the description
optimizer is the one running this session (as the environment / system prompt states) — so the trigger
judgment matches real use.

## Definition of Done

- You read the official `skill-creator`, or **reported its absence** and got approval to proceed with the
  summarized methodology.
- `.claude/skills/<name>/SKILL.md` exists. Kebab `name` = directory name, and a dense English "pushy"
  `description`.
- The `description` passes the §2 admission criterion — no line that does not help the invocation decision, no
  claim the body does not support, and no fact removed that the body does not hold.
- **The §4 sweep is accounted for** — reported the CI results of `skill-lint` and `adr-lint`, or wrote 「CI で確かめる」 where a result is pending.
- No eval artifacts are committed (the workspace is under the gitignored `tmp/`).
- No protected path was touched. The change is limited to `.claude/skills/**`.
- You ran it once on a real problem whose answer you did not know, and fixed every place where the contract had
  no field and every field you could not fill.
- The user has reviewed the output and is satisfied (the official loop).
- Ran `make ai-md-lint` once at the end with `MD_GLOBS` limited to the written files and recorded its exit code. Report fixes made after that run as 「CI で確かめる」.
- For every `SKILL.md`, `references/`, and `prompts/` file (those that are paired) whose translation §3 requires
  syncing, you synced the translation with `/canonicalize-doc`, and `doc-pair-lint` is reported the same way as the §4 sweep.
- If a skill or role you newly added or changed in content is not Claude-only, you invoked `/sync-ai` after
  verification, with this environment as the source. `make skill-lint` checks half of that existence — a skill
  or role present on only one side fails. To keep one as Claude-only, list it with the reason in the exception
  declaration under `scripts/lint/skill-lint/`.
