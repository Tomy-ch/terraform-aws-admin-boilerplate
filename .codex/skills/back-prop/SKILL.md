---
name: back-prop
description: >-
  Audit drift across repository layers after changes spanning several layers, before a release or during a periodic sweep (「README とコードのずれを洗って」「宣言が古くなっていないか」). Check declarations such as README prose against the implementation, look for recurring patterns missing from READMEs, and detect skill instructions that duplicate canonical documents. Use sync-readme for README listings, impl-review for a single diff, settle-comments for comment cleanup and interpretation-audit for rechecking official implementation reference records.
---

# Checking drift between declarations and implementation

This skill is the integrator for drift detection across layers. **It delegates detection per layer to a read-only role**,
aggregates the results, and then runs the per-item approval and write loop **itself**.

## Contract

| | |
| --- | --- |
| **Owns** | Detecting drift between declarations (READMEs, Contract tables, `AGENTS.md` *Current wiring state*, skill bodies) and the tree; per-item approval; writing to the body of layer READMEs |
| **Never** | Rewriting implementation code / rewriting ADR bodies or `AGENTS.md` / changing supported or unsupported / writing without approval / letting a detector write |
| **Starts when** | After touching several layers, before a release, or as a periodic sweep |
| **Stops when** | Every finding has been approved or rejected. The user can stop at any time |

## When not to use this skill

- **Drift between a README's listing and the structure on disk** — `sync-readme`. That skill asks "does the README's listing
  match what exists on disk". This skill asks "does the README's **prose** explain what the tree does now".
  Neither is a subset of the other. They overlap only in the listing sections.
- **Review of one change** — `$impl-review`. Its `doc-accuracy` and `declaration-drift` finders look at drift within the
  range that change touched. This skill sweeps layer by layer, independent of any change.
- **Comment stock** — `settle-comments`.
- **Whether the `Official implementation reference` section matches what the official sources say now** — `interpretation-audit`.
- **Fixing implementation code.** Findings are presented. The user fixes them.

## Shape: parallel detectors, approval by the integrator

Detection is delegated to the read-only [drift-detector](../../agents/drift-detector.toml), once per in-scope layer.
When delegation can run in parallel, launch them together.

A detector only presents findings with reasons and options. It does not ask the user and does not write. The approval and
write loop runs **here**, in a single thread, after aggregation.

**The detection criteria are owned solely by [`.claude/skills/back-prop/prompts/detect-drift.md`](../../../.claude/skills/back-prop/prompts/detect-drift.md).** Neither this skill nor the role definition
restates the criteria. Both read that file. What follows is only the assembly procedure.

## Step 0 — Confirm scope and categories

Determine the default from the diff, then ask two questions together and wait for the answers.

1. `back-prop の範囲を選んでください`
   - `変更ファイルのみ（ベースとの diff。触れた層だけ起動）`
   - `リポジトリ全体（すべての層を起動）`
   - `特定の層のみ（続けて指定）`
   - `キャンセル`
2. `検出する drift の種別を選んでください（複数選択。既定はすべて）`
   - `(A) 宣言 → 木` / `(B) 木 → README の未記載の形` / `(C) スキル ↔ 正本の重複`

**(C) does not depend on `.tf`**, so it is worth choosing even when the diff is prose only. A prose-only change is exactly what
shifts the copies of rules that skills carry.

## Step 1 — Resolve layers and file lists

For "changed files only":

```sh
BASE=$(gh pr view --json baseRefName -q '.baseRefName' 2>/dev/null || make -s base-branch)
test -n "$BASE" || { echo "ベースブランチを解決できませんでした"; exit 1; }
git diff --name-only "origin/${BASE}...HEAD"
```

The existing pull request's `baseRefName` takes precedence. The drift reported belongs inside the diff the PR shows.
Without a PR, `make base-branch` resolves the live release line from the actual state of `origin`. `gh repo view --json defaultBranchRef`
is not a substitute. GitHub's default branch keeps answering the previous release line.

**If the base cannot be resolved, stop instead of continuing.** An empty file list launches zero detectors and reports zero
drift. That is indistinguishable from a clean run.

**Get the list of layers by enumerating directories on every run. Do not keep a list here.** Layers take these shapes.

| Layer | Range |
| --- | --- |
| `usecases/<name>` | Each directory directly under `usecases/` |
| `modules/<name>` | Each directory directly under `modules/` |
| `env/<env>` | Each directory directly under `env/` (including `identity/`). If it has no README, there is no write target and its findings are report-only |
| `scripts` | All of `scripts/`. A nested README (`scripts/**/README.md`) is treated as the declaration for the files under it |

**The range of code examined and the write target of a finding are separate.** A layer only decides the code range. The
write target is the canonical README the finding points at (or none, if there is none).

Assign the changed files to these layers by path, and decide which layers to launch. Into each layer's `files`, put the
changed files plus the README that owns that layer and the canonical sources the comparison needs (the implementation, tests,
ADRs and so on that the README names).

`AGENTS.md` *Current wiring state* is a declaration of every layer. For "whole repository", or when any of `AGENTS.md`,
`env/**` or `usecases/**` is in scope, include it in the `docs` launch as a target of (A).

When (C) is chosen, also resolve the prose corpus — the bodies of layer `README.md` files, `docs/adr/*.md`, `usecases/*/docs/adr/*.md`
and `.codex/skills/*/SKILL.md`.
For "changed files only", intersect it with the diff. If the intersection is not empty, add one `docs` detector launch. For
the whole repository, always add it. **Pass (C) only to the `docs` launch and remove it from the `categories` of layer
launches.** Passed per layer, the same copy in the same skill becomes a finding once per layer.

For a diff-scoped (C), put **both sides** into the `docs` launch's `files`: the changed files and what they are compared against.
If a README or ADR changed, `rg` for its path, its ADR number (`ADR-<number>`) and words of the rule's subject, and add the
`SKILL.md` of every skill that could restate it. If a skill changed, add the READMEs and ADRs its body names and the ones hit by
words of the same subject.

**Only when there is nothing at all to scan for the chosen categories**, report that and finish. For example, even a Go-only
change under `scripts/` is a target for comparison against the prose of `scripts/README.md`.

## Step 2 — Launch the detectors in parallel

For each in-scope layer, and for `docs` when needed, delegate to the role in `.codex/agents/drift-detector.toml`.
When delegation can run in parallel, launch them together, and pass each one the following.

- `layer` — the layer name. `docs` for a prose-only launch
- `files` — the file list resolved in Step 1
- `categories` — the subset of chosen categories
- `baseRef` — the base branch

Each detector's last message is its findings. Collect them together with the layer name.

When delegation is not possible, read the role's instructions and the shared criteria in this session and perform the same
procedure layer by layer. Report that detection is less independent than with delegation. The integrator performs approval
and writing in a single thread.

## Step 3 — Aggregate (read-only intermediate check)

Combine the findings into one Japanese summary, grouped by layer and category. **Let the user see the whole surface before
any decision.**

```text
back-prop drift の検出結果（範囲: <X>、種別: <選んだ種別>）

[<層>]  A <n> / B <m> / C <k>（うち報告だけ <r>）
  ...（各所見: 該当・正本・理由・選べる手・書き込みの可否・確度）

所見の合計: <sum>。これから1件ずつ承認か棄却かを確かめます。
```

When every detector returned nothing, **state which layers were examined.** A clean report that does not name its scope is
indistinguishable from a run that launched nothing.

## Step 4 — Per-item approval and writing (single thread)

For each finding, the **integrator** drives the decision.

1. Proceed according to the finding's `書き込みの可否` (writability).
   - **`統合役が書ける`** (the integrator can write) — README prose within the write scope. Present the options to the user one finding at a time, and go to 2 if they choose to update.
   - **`引き継ぐ`** (hand off) — a skill body (category C). Present the options to the user one finding at a time, and go to 3 once they consent to the hand-off.
   - **`報告だけ`** (report only) — leave it in the report with whose decision it is.
2. When a change to **README prose** is approved: state the reason, show a before-and-after draft, and write after a final confirmation.
3. Once consent to hand off a **skill** change is given, show the path to edit and the proposed change (before and after), and get approval for the edit itself.
   At the stage where only the hand-off has been consented to, do not hand over the proposed edit. Return the approved proposal and
   the finding to the user, and direct them to make that edit with /manage-skill on the Claude side. The Codex side is updated from
   the Claude side with /sync-ai.
4. For a **code fix**: present it as the user's work. This skill never writes implementation code.
5. When a finding is drift between a README's listing and disk, pass it to `$sync-readme`. Do not fix the listing here.
6. Go through every finding. The user can stop at any time.

### Write scope

What is written is limited to **the body of a layer's `README.md` that describes what the tree does now**, for approved items.
A proposal to add text as a rule, guarantee or convention, for which no check that would fail it can be named, stays in the report
([ADR-0701](../../../docs/adr/0701-documentation-ownership-and-language.md) decision 12, `AGENTS.md` *Trip-wires* 6).

The following are not written. They are report-only.

| Not written | Reason |
| --- | --- |
| A mismatch between a Contract table and the tree | The paragraph below |
| A change to supported / unsupported | Judging a requirement out of scope is a stop point ([ADR-0102](../../../docs/adr/0102-use-case-centric-scope.md) decisions 5 and 7, `AGENTS.md` *Where you may stop*) |
| The `Official implementation reference` section | Owned by `interpretation-audit` ([ADR-0206](../../../docs/adr/0206-official-implementations-as-reference.md) decisions 8, 12 and 13) |
| terraform-docs generated regions | Generated artifacts (`AGENTS.md` *Trip-wires* 4) |
| `AGENTS.md`, ADR bodies | Protected documents (`AGENTS.md` *Protected documents*) |
| Implementation code | Outside this skill's scope |

A Contract table is README prose, but it states the public contract ([ADR-0201](../../../docs/adr/0201-public-interface-policy.md)).
A mismatch between the table and the tree is a disagreement between two sources that claim authority (`AGENTS.md` *Trip-wires* 5).
Do not align the README to the tree here. Show both locations, keep it report-only, and return the choice of which to move
to the user. Changing a `variable` / `output` on the tree side is a change to the public contract.

After writing, pass only the paths of the files this run wrote to `MD_GLOBS` of `make ai-md-lint`. Leave the other gates to CI.

## Step 5 — Completion report (Japanese)

```text
back-prop 完了（範囲: <X>、種別: <選んだ種別>）

[<層>]  所見 <N>、README の更新 <X>、Claude 側のスキル変更として返したもの <Y>、コードの修正を返したもの <Z>、報告だけ <R>、無視 <W>

所見の合計: <sum>、README への書き込み: <sum>、報告だけ: <sum>
```

**State plainly what was not covered** — layers left out of scope, categories not chosen, detectors that could not run. An
omission left unstated is read as "that part was clean".

## What the AI may change

Before asking for approval of a draft, check the path against `AGENTS.md` *What you may change*. Layer READMEs writable by
default are limited to those under `usecases/`, `modules/` and `env/`.
A README under `scripts/` becomes a write candidate only when edits to that path have been explicitly requested. Otherwise it is report-only.
Detectors never write.

## Do / Do NOT

- Confirm scope and categories once, before reading anything
- Resolve the base the same way as `commit` / `submit-pr`. Stop if it cannot be resolved
- Get the list of layers by enumerating directories on every run
- Pass the resolved file lists and delegate per layer. Launch them together when parallel delegation is possible
- Show the aggregate before any decision. Name the layers examined, especially on a clean run
- Before writing, show the reason and a before-and-after draft
- Show the skill edit target and proposed change, get approval for the edit, and return the approved proposal to the user to carry out with /manage-skill on the Claude side
- Do not let detectors write or ask the user
- Do not write implementation code, ADR bodies, `AGENTS.md`, supported / unsupported, the `Official implementation reference` section, or generated regions
- Do not make a finding of a (B) with fewer than three sites
- Refer to the shared criteria for detection
- Do not commit or push
