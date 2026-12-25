---
name: back-prop
description: Sweep for drift between what this repository's declarations say and what its tree does, across layers — a `usecases/<name>/README.md`, Contract table, supported / unsupported list or `AGENTS.md`'s wiring-state section that describes something the tree no longer does; a shape the tree repeats at three or more sites that no README documents; a skill whose body restates a rule a README or ADR already owns. It fans read-only detectors out per layer, shows the whole surface first, then runs a per-item approval loop and writes only the approved README prose itself. Use it after a change that touched several use cases, modules or env roots, before a release, or as a periodic sweep — 「README とコードのずれを洗って」「宣言が古くなっていないか」「back-prop」. Do NOT use it to fix a README's file listing against disk (`sync-readme`), to review one diff (`/impl-review`, whose `doc-accuracy` and `declaration-drift` finders cover a single change), to judge comment stock (`settle-comments`), to re-check the `Official implementation reference` records against upstream (`interpretation-audit`), or to change implementation code, ADR bodies or supported / unsupported — those are reported, never written.
---

# Back Prop

This skill is the integrator for drift detection across layers. **It launches read-only detectors per layer, in parallel**,
aggregates their results, and then runs the per-item approval and write loop **itself**.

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
- **Review of one change** — `/impl-review`. Its `doc-accuracy` and `declaration-drift` finders look at drift within the
  range that change touched. This skill sweeps layer by layer, independent of any change.
- **Comment stock** — `settle-comments`.
- **Whether the `Official implementation reference` section matches what the official sources say now** — `interpretation-audit`.
- **Fixing implementation code.** Findings are presented. The user fixes them.

## Shape: parallel detectors, approval by the integrator

Detection is delegated to the read-only [`drift-detector`](../../agents/drift-detector.md). **Launch it once per in-scope
layer, all in one message, so they run in parallel.** There is one role definition and many launches. A role file per layer
would mean maintaining the same logic once per layer, and the copies are what rot.

A detector only presents findings with reasons and options. It does not ask the user and does not write. The approval and
write loop runs **here**, in a single thread, after aggregation.

**The detection criteria are owned solely by [`prompts/detect-drift.md`](prompts/detect-drift.md).** Neither this skill nor
the role definition restates the criteria. Both read that file. What follows is only the assembly procedure.

## Step 0 — Confirm scope and categories (one `AskUserQuestion`)

Determine the default from the diff, then ask two questions together.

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

Map the changed files to these layers by path, and **pass each layer's file list to its detector** (so the detector does not
re-resolve git).

`AGENTS.md` *Current wiring state* is a declaration of every layer. For "whole repository", or when any of `AGENTS.md`,
`env/**` or `usecases/**` is in scope, include it in the `docs` launch as a target of (A).

When (C) is chosen, also resolve the prose corpus — the bodies of layer `README.md` files, `docs/adr/*.md`, `usecases/*/docs/adr/*.md` and `.claude/skills/*/SKILL.md`.
For "changed files only", intersect it with the diff. If the intersection is not empty, add one `docs` detector launch. For
the whole repository, always add it. **Pass (C) only to the `docs` launch and remove it from the `categories` of layer
launches.** Passed per layer, the same copy in the same skill becomes a finding once per layer.

**Use the diff to narrow which layers launch, not to cut what the comparison needs.** For a layer launch, put into `files` the
changed files plus that layer's README and the canonical sources the comparison needs (the `.tf`, tests and ADRs the README
names). For the (C) `docs` launch, include **both sides of the comparison**.
If a README or ADR changed, add the `SKILL.md` of every skill that could restate it — the skills that name it by path, plus the
skills that `rg` hits on the ADR number (`ADR-<number>`) or on words of the rule's subject. If a skill changed, add the READMEs
and ADRs that skill could restate (the ones its body names, and the ones hit by words of the same subject).

**Only when there is nothing at all to scan for the chosen categories**, say so and finish cleanly. Do not judge by file
extension. Even a Go-only change under `scripts/` is a target for comparison against the prose of `scripts/README.md`.

## Step 2 — Launch the detectors in parallel

For each in-scope layer, launch `drift-detector` with the **Agent tool**. Issue them as **several calls in one message** so
they run in parallel. Pass each one:

- `layer` — the layer name. `docs` for a prose-only launch
- `files` — the file list resolved in Step 1
- `categories` — the subset of chosen categories
- `baseRef` — the base branch

Each detector's last message is its findings. Collect them together with the layer name.

> If roles cannot be launched in this environment, follow `prompts/detect-drift.md` inline instead. The approval and write
> loop is still run by the integrator in a single thread.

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

1. Sort findings into three by their `書き込みの可否` (writability).
   - **`統合役が書ける`** (the integrator can write) — the body of a layer README. Go to 2 below
   - **`引き継ぐ`** (hand off) — a skill body (category C). Go to 3 below. Do not write here. Get consent to hand off to `/manage-skill`
   - **`報告だけ`** (report only) — everything else. Do not put it up for approval. Leave it in the report with whose decision it is

   For the first two, `AskUserQuestion` with the options the detector presented (`コードの修正` / `README の更新` /
   `規則の緩和` / `スキルの簡略化` / `無視`).
2. When a change to **README prose** is approved: state the reason, show a before-and-after draft, and write after a final confirmation.
3. When consent is given to hand off a change to a **skill**: do not edit the body here. Pass it to `/manage-skill` with the
   finding. That skill is the only entry point to `.claude/skills/**`, and it also calls `/sync-ai` for skills that are not
   Claude-only. `/manage-skill` treats its invocation as an instruction to edit, so **before passing it on, show the target
   path and the proposed change (before and after) and get approval for the edit itself.** Consent to hand off alone does not
   proceed to the edit.
4. For a **code fix**: present it as the user's work. This skill never writes implementation code.
5. When a finding is drift between a README's listing and disk, pass it to `/sync-readme`. Do not fix the listing here.
6. Go through every finding. The user can stop at any time.

### Write scope

The only thing written is **the body of a layer's `README.md`**, for approved items, and within that **only statements of fact
describing what the tree does now**. A proposal to add text as a rule, guarantee or convention ("do X", "guarantee X") stays
report-only unless a check that would fail it can be named. With or without approval, it would add a claim with no means of
checking to a document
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

After writing, run `make ai-md-lint` against **only the files this run wrote**. Leave the other gates to CI.

## Step 5 — Completion report (Japanese)

```text
back-prop 完了（範囲: <X>、種別: <選んだ種別>）

[<層>]  所見 <N>、README の更新 <X>、/manage-skill へ <Y>、コードの修正を返したもの <Z>、報告だけ <R>、無視 <W>

所見の合計: <sum>、README への書き込み: <sum>、報告だけ: <sum>
```

**State plainly what was not covered** — layers left out of scope, categories not chosen, detectors that could not run. An
omission left unstated is read as "that part was clean".

## What the AI may change

Invoking this skill does not widen `AGENTS.md` *What you may change*. Only layer `README.md` files in the default range
(`usecases/`, `modules/`, `env/`) may be written. READMEs under `scripts/` are outside the default range. They become write
candidates only when the user has explicitly asked for edits to that path. Otherwise they are report-only. Before approving a
draft, confirm that the path is in range. Detectors never write.

## Do / Do NOT

- ✅ Confirm scope and categories once, before reading anything
- ✅ Resolve the base the same way as `commit` / `submit-pr`. Stop if it cannot be resolved
- ✅ Get the list of layers by enumerating directories on every run
- ✅ Launch detectors in parallel in one message, and pass them the resolved file lists
- ✅ Show the aggregate before any decision. Name the layers examined, especially on a clean run
- ✅ Before writing, show the reason and a before-and-after draft
- ✅ Hand changes to skill bodies to `/manage-skill`
- ❌ Launch detectors sequentially, or let detectors write or ask
- ❌ Write implementation code, ADR bodies, `AGENTS.md`, supported / unsupported, the `Official implementation reference` section, or generated regions
- ❌ Present a (B) with fewer than three sites
- ❌ Restate the detection criteria here (point to `prompts/detect-drift.md`)
- ❌ Commit or push
