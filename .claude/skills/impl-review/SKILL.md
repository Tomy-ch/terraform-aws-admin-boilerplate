---
name: impl-review
description: >-
  Local adversarial, low-bias review of THE CHANGE ITSELF, run on a model different from the implementer's, with lenses for ADR conformance and placement, gate discipline, security, correctness, declaration drift and documentation accuracy — plus a mechanical stage that reads what CI's gates said about the change. Scope (changed files / branch-vs-base diff / specific paths) and reviewer model are confirmed at the start, along with the model of an additional Codex CLI reviewer whenever the chosen scope lets it run (`--codex-model <model>` presets it, `--codex-model none` disables it); findings are reported in Japanese and posted to the branch's PR as inline comments by default (`--no-comment` to skip). Read-only on source — every lens reports and the user fixes. Use before commit / PR to get an independent second opinion the implementer's own model would not surface. Its subject is the implementation and nothing else: it carries no test lens and no comment lens and chains no other skill — `/test-review` is the peer asked for separately under *Review arrangement* in `AGENTS.md`, and the comment stock is `/settle-comments`, which runs as the last step of implementing rather than as a review. Do NOT use it to review tests (`test-review`) or comments (`settle-comments`).
---

# Impl Review

Independent, adversarial, **different-model** code review you can run locally. The implementer's own model has blind spots; the whole point is to review with another model so those blind spots get caught. Built on the finder → verify pattern, plus a mechanical stage that reads what CI's gates said about the change instead of predicting it.

## When to Use

- Before committing / opening a PR, to get a second opinion the implementer's model would not produce on its own.
- When the change touches an area that holds decisions (`docs/adr/**`, `.github/settings/**`, `mise.toml`, `.github/egress.toml`, `*-pin.toml`). Drift between a declaration and reality holds while the tests keep passing.
- When the change adds or fixes a check itself (the tools in `scripts/**`, `.makefiles/**`, workflows). **Gates break toward "reporting green while looking at nothing"**, so passing is no evidence that a gate works.

Do NOT use this skill for:

- Style / formatting — `make go-fmt` / `make go-lint`.
- Applying fixes — this skill is read-only on source; it reports, the user fixes.
- Auditing the tests (`/test-review`) — a peer, not a sub-step — or the comments (`/settle-comments`), which the implementation already settled before this review was asked for.

## Contract

| | |
| --- | --- |
| **Owns** | The change itself (adr-conformance / adr-placement / gate-discipline / security / correctness / declaration-drift / doc-accuracy) |
| **Never** | The test viewpoint (`test-review`) / the comment viewpoint (`settle-comments`) / invoking other skills |
| **Starts when** | A reviewable diff and its intent exist |
| **Stops when** | A tier 1 finding needs a human design decision |

## Core Idea — reviewer ≠ implementer

Bias reduction is the design constraint, not a nicety. Reviewers therefore run as **subagents on a different model than whoever wrote the code**:

- The reviewer agents (`adversarial-reviewer`, `review-verifier`) default to **`sonnet`** in their frontmatter, which differs from the usual Opus implementer.
- **The reviewer model is chosen by the user in Step 0.** The options are `fable` (Fable 5) / `sonnet` / `opus` / `haiku`, plus an *auto* default that resolves to a model ≠ the session's implementer. Pass the chosen model to every reviewer subagent via the `Agent` tool's `model` parameter (it takes precedence over the agent file's `sonnet` default) — e.g. `opus` for depth, `haiku` for a cheap divergent pass, `fable` for a fresh independent perspective.
- **The orchestrator MUST guarantee reviewer ≠ implementer.** If the user selects the same model as the session's implementer, warn that it undermines the different-model bias reduction and confirm before proceeding. Never silently let reviewer and implementer be the same model.
- **Whichever Claude model is chosen, the finders, the verifiers and the implementer share one company's training.** To reduce that overlap of bias, run Codex CLI (a model from another company) in parallel as an additional finder (Step 2a). Its findings also go through `review-verifier`; never adopt them as is. The procedure is owned by `.claude/skills/impl-review/references/codex-reviewer.md`.
- Reviewer subagents are **read-only** (their agent files grant no Edit/Write) — they only return findings, and this skill never mutates source at all. What to change is the user's call, made from the report.

**This skill audits the change and nothing else.** It has no test lens and no comment lens, and it
invokes no other skill. Those are `/test-review`'s and `/settle-comments`'s subjects, each asked for and
run in its own right beside this one, per *Review arrangement* in `AGENTS.md`. A review skill
that offers to run the next one makes the subjects stop being independently answerable and lets a
drift in one skill's question silently drop the other two from every flow that went through it.

## Precedence — findings are ranked, not just collected

Reviewers disagree, overlap, and report the same fact in two vocabularies. Without a ranking the
report is a flat list in which a comment nit outranks a wrong aggregate boundary because its finder
called it "high". The tiers in the Step 2 table are that ranking:

| Tier | Lenses | What it decides |
| --- | --- | --- |
| 1 | `adr-conformance`, `adr-placement` | Whether the change follows the decisions, and whether those decisions bind the right scope — what the code **should be** |
| 2 | `gate-discipline`, `security`, `correctness` | Whether it **works** — above all, whether a check silently narrows its scope |
| 3 | `declaration-drift`, `doc-accuracy` | Whether the declaration and reality **have drifted apart** |

**A change at a higher tier propagates downward; a lower tier does not, as a rule, act on a higher
one.** Fixing an implementation that violates an ADR invalidates the behavior verified against that
implementation. A naming finding never overturns a decision. Four consequences follow, and each of them is a rule, not a
suggestion:

1. **Order the report by tier, then by severity within a tier** — never by severity alone. A tier-3
   `high` sits below an `adr-conformance` `medium`, because the ADR finding may delete the code the
   lower one is about.
2. **Mark a lower-tier finding 保留 while a higher-tier finding it depends on is unresolved.** Report
   it, say what it is waiting on, and do not present it as actionable. Re-check it after the
   higher-tier decision lands; it often disappears.
3. **When two tiers report the same fact, keep the higher tier's framing and fold the lower one in as
   corroboration** — one finding, not two. Two entries for one fact reads as two problems and
   double-counts the change's apparent risk.
4. **Agreement among lenses at the same tier raises confidence; agreement from a lower tier does
   not raise a higher finding's severity.** Two tier-2 lenses independently reaching the same defect
   is strong evidence — say so. A tier-3 lens agreeing with a tier-1 finding adds nothing to its
   severity, though it may be cited as support.

**The exception is criticality, and it is yours to notice, not to resolve.** A lower-tier finding
can be the more urgent one — a gate that reports green while inspecting nothing does not wait for an
ADR debate. When a lower-tier finding looks critical enough to outrank the tier above it,
**do not silently reorder: present both and ask the user.** The ranking exists so that ordinary
disagreements resolve without a human; a finding that breaks the ranking is exactly the case a human
should see.

## Step 0 — Confirm Scope

Call `AskUserQuestion` immediately. Default-detect scope by checking branch vs base; if there are unmerged commits, default to "changed files", otherwise "whole working tree / specific paths".

Resolve the base like this — the review has to cover the same diff the pull request shows, so an
existing PR's `baseRefName` wins; with no PR, `make base-branch` resolves the latest release line
(this repo's base is always a `release/*` branch) from `origin`'s live state. Do not fall back to
`gh repo view --json defaultBranchRef`: the GitHub default branch keeps answering with an earlier
release line, which silently widens the diff to a generation of changes nobody asked to review.

```sh
BASE=$(gh pr view --json baseRefName -q '.baseRefName' 2>/dev/null || make -s base-branch)
test -n "$BASE" || { echo "ベースブランチを解決できませんでした"; exit 1; }
git diff --name-only "origin/${BASE}...HEAD"
```

```text
質問: どの範囲をレビューしますか？
選択肢:
  - 変更ファイルのみ（ベースブランチとの diff）  ← 未マージのコミットがある場合の既定
  - 作業ツリーの未コミット変更（git status の差分）
  - 特定のパス/ファイルを指定
  - キャンセル
```

### Reviewer model selection

In the same `AskUserQuestion` call (a second question alongside scope), ask which model the
reviewer subagents run on. `fable` (Fable 5) is available alongside the existing tiers:

```text
質問: レビュアーをどのモデルで実行しますか？（バイアス低減のため 実装者 ≠ レビュアー を推奨）
選択肢:
  - 自動（実装者と異なるモデルを既定選択）  ← 既定
  - fable（Fable 5）
  - sonnet
  - opus（深掘り）
  - haiku（安価・高速な発散パス）
```

*Auto* resolves to the agent-file default (`sonnet`) when the implementer is not `sonnet`,
otherwise to a different tier. If the user picks the implementer's own model, warn (per Core
Idea) that it weakens the different-model guarantee and confirm before continuing. The chosen
model is passed to every `adversarial-reviewer` / `review-verifier` `Agent` call via the
`model` parameter in Step 2 and Step 3.

### Codex model selection

If Codex runs on the default scope (there are unmerged commits and the branch comparison is the default), add the
Codex model as a third question in the same `AskUserQuestion`. When to ask and when not to (working-tree diff,
`--codex-model`, `codex` absent) is owned by `.claude/skills/impl-review/references/codex-reviewer.md` §1. How to choose the recommendation (difficulty criteria) and
the shape of the options are owned by `.claude/skills/impl-review/references/codex-run.md` §2.

**Three questions, and no more.** There is no test question and no comment question here. Those
subjects belong to `/test-review` and `/settle-comments`, which the user asks for separately; folding
them in would put a decision about one subject inside a run started for another, and would make this
skill the single point through which the other two are remembered.

### Flags

- `--codex-model <model>` — fixes the Codex model for Step 2a and skips the Codex question. With `none`, Step 2a does not run.
- `--no-comment` — suppress Step 6 (do not post to the PR); produce the local report only. **Default is opt-out**: when an open PR exists for the current branch, Step 6 posts the surviving findings as inline review comments unless this flag is given.

## Step 1 — Gather Context

```bash
make -s closed-loop-mark NAME=reviewStartedAt >/dev/null 2>&1 || true   # 窓に段を打刻する（ADR-0703 決定7）。失敗しても止めない
```

- Resolve the base ref and produce the review target: `git diff <base>...HEAD` (`git diff` if uncommitted),
  and the list of changed files (`git diff --name-only ...`).
- **Determine the areas touched.** The lenses that run differ by area.

  | Area | Path | What can break |
  | --- | --- | --- |
  | Decision (root) | `docs/adr/**` | Divergence between decision and implementation, supersede chains, number references, **whether a use-case-specific judgment has leaked into root** |
  | Decision (use-case) | `usecases/<use-case>/docs/adr/**` | Overriding a root ADR, leaving in place a judgment that should be promoted |
  | Operations tooling | `scripts/**` | **A check that has lost its target and still returns green** |
  | Declaration | `mise.toml` / `.github/settings/**` / `.github/egress.toml` / `*-pin.toml` | Drift between declaration and reality |
  | CI | `.github/workflows/**` / `.github/actions/**` | Checks that never start, excess permissions, interpolation injection |
  | Execution environment | `docker/**` / `docker-compose.yaml` / `.makefiles/**` | Duplicated version sources, duplicated check definitions |
  | Infrastructure | `usecases/**` / `modules/**` / `env/**` / `*.tf` | Public contract, least privilege, Policy invariants, test-layer assignment |

- **For a change that touches a declaration, sweep every reader of it.** Versions, patterns and allowlists are read in
  several places. A state where only one side was updated cannot be detected until both are run.

- **Decide first which set of ADRs governs.** ADRs have two tiers (ADR-0001 decisions 12-14).

  ```sh
  # root
  ls docs/adr/*.md
  # 触れたユースケースの use-case ADR（存在すれば）
  ls usecases/<use-case>/docs/adr/*.md 2>/dev/null
  ```

  **The placement itself expresses the scope of ownership** (decision 14), so "where it sits" is not formatting to skip
  over; it is the declaration of whom the decision binds. A change that touches usecases/foo/ is bound by **both** the
  root ADRs and usecases/foo/docs/adr/. It is not bound by usecases/bar/docs/adr/.

## Step 2 — Fan-out Finders (different model, concurrent)

Spawn all finders concurrently (issue every `Agent` call in a single message). Apply the model rule
from Core Idea — pass the Step 0 user-selected reviewer model to every `Agent` call via the `model`
parameter.

Every lens except `doc-accuracy` uses `adversarial-reviewer` (`agentType: "adversarial-reviewer"`, `label` is `find:<lens>`).
`doc-accuracy` uses `doc-reviewer`, the dedicated role that checks prose claims against the real files (`agentType: "doc-reviewer"`, `label` is `find:doc-accuracy`).
Pass both the reviewer model chosen in Step 0, and send their findings through the same Step 3 `review-verifier`.
In addition to the common content, give `doc-accuracy` the list of target documents, the line policy (for a diff scope, the sentences
that contain changed lines; for explicit paths, the whole document), and the tree to check against (the working tree by default; the
tree at that commit when a commit is named). Give the Codex of Step 2a the same conditions.
Put only the English canonicals in the list of target documents, not the Japanese translations (`*.ja.md`) — `make doc-pair-lint`
checks mechanically that a translation's structure matches its canonical (ADR-0701 decision 7). Semantic drift in a translation's
sentences is owned by the side-by-side reading of `/canonicalize-doc` within the change that altered the translation.
**In the same message, start the Codex of Step 2a in the background.**

| Finder | Tier | Run when | What it looks at |
| --- | --- | --- | --- |
| `adr-conformance` | 1 | always | Whether the change violates a decision of the ADRs that own the areas it touches. **If it can be written without reading an ADR, it is not this lens's subject** |
| `adr-placement` | 1 | When `docs/adr/**` or `usecases/*/docs/adr/**` is touched | Whether the decision sits at the right tier, and whether the dependency direction stays root → use-case |
| `gate-discipline` | 2 | When `scripts/**` / `.makefiles/**` / `.github/workflows/**` is touched | Paths where a check **returns success with nothing to inspect**, swallowed return values, branches that silently narrow scope |
| `security` | 2 | always | Least privilege, credential paths, secret exposure, injection |
| `correctness` | 2 | always | Logic errors, boundaries, error handling |
| `declaration-drift` | 3 | When a declaration is touched | Whether every reader of the declaration follows it. Duplicated versions, patterns and allowlists |
| `doc-accuracy` | 3 | When documents (`**/README.md`, `docs/**`, `usecases/*/docs/**`; excluding `.claude/**` and `.codex/**`) are touched | Whether the changed prose claims match the tree, and whether the change adds claims with no means of checking (ADR-0701 decisions 12 and 13). The ripple to readers of a changed declaration is `declaration-drift`'s. When the two return the same fact, fold it into one and write it in `declaration-drift`'s frame |

Every prompt must include: the lens name and its definition, the base ref, the changed-file list and the diff, and
**pointers to the ADRs that own the area** (`docs/adr/README.md` and the paths of the relevant ADRs).

### `adr-placement` lens definition

It looks at ADR-0001's placement, ownership, dependency direction and promotion. **The subject is not whether the ADR's
content is right, but whom the decision is set to bind.**

- **Placement** (decisions 12-14) — `docs/adr/` if repository-wide; `usecases/<use-case>/docs/adr/` if the judgment
  concerns the internal implementation of a specific use case. Whether a per-resource root ADR has been newly created (decision 16).
- **Subject** (decision 15) — whether the subject is an AWS resource. It should be "how the use case guarantees its
  network boundary", not "how to build a Security Group".
- **Dependency direction** (decisions 17-19) — **whether a root ADR depends on the implementation details of a specific
  use case.** Even where it mentions one as an example, whether the text presumes its existence. Item 5 of `make adr-lint`
  mechanically checks references to `usecases/<use-case>/` itself or to paths under it, but **a form that brings in only the premise without writing a path
  is not caught by the machine** — that is this lens's share.
- **Promotion** (decisions 20-22) — whether it stays a use-case ADR although the same principle applies to two or more use cases.
  Conversely, whether it was raised to root only on the grounds that "it uses the same resource" or "the implementation is similar" (decision 21).
  **The promotion judgment itself is a stop point** (`AGENTS.md`) — raise it as a finding; do not decide it yourself.
- **What not to make an ADR** (decisions 24-25) — whether an ADR contains a rule whose breach breaks nothing.
  Judge by whether you can state "what breaks when the rule is broken".

### `gate-discipline` lens definition

This lens looks at this repository's signature failure mode; it was not brought in from another repository.

> Gates break toward *inspecting nothing and reporting a clean run*.

What to look for specifically:

- A path that returns success when the check has 0 targets (no sentinel, or the sentinel can be bypassed)
- Treating unparsable input as **silently dropped** (not as an error)
- Swallowing returned errors
- In a check that involves extraction, not reconciling the extracted count against an independent path
- A check defined in two places, where only one of them can be updated
- A suppression with no reason and no withdrawal condition, or a suppression unit that is too broad (per rule or per scanner)

**No lens here audits the tests or the comments.** A finding that the change is untested belongs to
`/test-review`, and one about a comment's content belongs to `/settle-comments`. If a lens surfaces
either in passing, say so in the 補足 section as an observation and name the skill that owns it.

## Step 2a — Codex reviewer (a model from another company, concurrent)

Follow `.claude/skills/impl-review/references/codex-reviewer.md` (how to hand over the diff and the lenses, how to treat findings, the report) and the
`.claude/skills/impl-review/references/codex-run.md` it points to (tree extraction, starting and timeout, cleanup). Cut the Step 1 diff at the head SHA
fixed there too. This skill decides only these three things.

- **Diff target**: `.` (the whole diff).
- **Sections embedded as lenses**: the section of this document whose heading starts with `## Step 2 —` (the finder table and
  each lens definition). Hand over the table's "Run when" column too — Codex does not look at lenses for areas that do not apply either.
- **Failure scenario**: "with which input or state, what happens".

## Step 3 — Adversarial Verify

Collect all findings — the Claude finders' and Codex's (Step 2a, handled per `.claude/skills/impl-review/references/codex-reviewer.md` §4) — and **dedup** by (file, line, claim) — and when two lenses report the same fact,
apply Precedence rule 4: keep the higher tier's framing, fold the lower one in as corroboration, and
carry ONE finding forward. Textual dedup alone does not catch this: the same defect arrives worded as
an architecture violation and as a type-design suggestion, and shipping both double-counts it. For each surviving finding, spawn one `review-verifier` subagent (concurrently), handing it the single finding + the base ref. Use `agentType: "review-verifier"`, `label` like `verify:<file>`, and the Step 0 user-selected reviewer `model` (same reviewer ≠ implementer rule). A Codex finding goes through exactly the same verifier as a Claude finding.

- Keep **CONFIRMED** and **PLAUSIBLE** findings. Drop **REFUTED** (but keep a count for the report).
- For a critical/high finding where a single verdict feels shaky, spawn 2–3 verifiers and go by majority — diversity beats one opinion on the findings that matter.

## Step 4 — Mechanical Verification (read what the gates said)

**Deterministic check output outranks the lenses' reports.** Put what the gates of the areas touched said in the report.
The place to read it is the Pull Request's CI: when the head under review has a Pull Request, read each gate's result there
(`gh pr checks <n>`, and the failed step's log). When CI has not reported on that head yet, when there is no Pull Request, or
when the review covers uncommitted changes (CI never saw them), write 「CI で確かめる」 for the gate. Never write "it should pass" for a gate nobody ran.

*Commands to use* in `AGENTS.md` decides whether to run a check locally. In this skill that means one case:
a single gate settles whether a finding is right. Run that gate once, over the smallest scope that settles it, after the
findings are collected.

| Area touched | Gates that judge it |
| --- | --- |
| `scripts/**` | `make ai-go-test` / `make ai-go-lint` / `make ai-go-fmt-check` / `make ai-test-mapping` / `make ai-cover-gate` |
| `docs/adr/**` / `usecases/*/docs/adr/**` | `make ai-adr-lint` |
| `.github/**` | `make ai-actions-lint` / `make ai-zizmor` / `make ai-egress-check` / `make ai-pin-actions-check` / `make ai-pin-images-check` / `make ai-pin-runners-check` |
| `.github/settings/**` | `make ai-required-check-lint` |
| `docker/**` | `make ai-docker-lint` / `make ai-trivy-config` |
| `*.md` | `make ai-md-lint`; also `make ai-skill-lint` for `.claude/skills/**` |
| `usecases/**` / `modules/**` | `make ai-ref-record-lint` |
| `usecases/**` / `modules/**` / `env/**` / `*.tf` | `make ai-tf-fmt-check` / `make ai-tf-validate` / `make ai-tf-test` / `make ai-tf-lint` / `make ai-trivy-config` / `make ai-checkov` / `make ai-kics` / `make ai-semgrep` / `make ai-tf-policy` |
| `.makefiles/terraform/**` / `scripts/terraform/tf-gates/**` / `scripts/terraform/tf-policy/**` | `make ai-tf-validate` (run the canary before the main sweep) / `make ai-tf-policy` |

**Before naming a gate, confirm with `make help` that the target exists** (match the name with `ai-` removed). This table is the
current wiring; do not report a result for a target that `make` does not have. What is not wired is owned by `AGENTS.md` *Current wiring state*
— writing "passed" for something that does not exist is the report this skill must avoid most.

**Report results exactly as they themselves reported.** Do not report through a filter that drops lines or counts.
When a gate fails, put its output before the lenses' findings.

## Step 5 — Synthesize Report (Japanese)

Produce one Japanese report:

```text
## ローカルレビュー結果（reviewer: <model> / implementer: <model>）

スコープ: <base>...HEAD（<N> files） / lens: <実際に走らせた lens のみを列挙>
Codex: <model>（<推奨の理由 / 呼び出し側の指定>） / <完了・指摘 n 件 | 未実行（理由） | 失敗（理由） | 時間切れ>
finder の由来: Claude のレンズ <a> 件 / Codex <b> 件 / 両方 <c> 件（dedup 後）
ゲートの結果: <CI で読んだゲートと判定（head の SHA） / 手元で走らせたゲートと判定>
CI で確かめるゲート: <まだ結果の無いゲート。無ければ「無し」>
未監査の観点: テスト（/test-review）・コメント（/settle-comments）は本スキルの対象外

### CONFIRMED（要対応）
- [重大度] タイトル — path:行
  - 問題 / 根拠 / 修正案
  - 由来: <レンズ名> / Codex / 両方
  - 検証: verifier 判定（+ 該当すればゲートの出力）

### PLAUSIBLE（要確認・判断保留）
- ...

### 補足
- REFUTED: <n> 件（finder が挙げたが verifier が否定。由来別に Claude <x> / Codex <y> / 両方 <z>）
- 対象外のゲートと、その理由（触れていない区分 / 未配線）
- 他スキルが所管する観点として気づいた点（あれば。所管スキル名を添える）
```

The `lens:` line lists only the lenses that actually ran. The `Codex:` line is mandatory even when Step 2a did not run — a report that drops it reads as if the second vendor had looked.

The **`未監査の観点:` line is mandatory**, and it is not boilerplate: this skill audits one of the
two review subjects and nothing of the comment stock, and a report that says nothing about either
reads as a full review to anyone who did not run them. State plainly that the tests were not looked
at here and that the comment pass belongs to the implementation that preceded this review,
so the omission is visible rather than inferred from a `lens:` list that never mentioned them. Do not
soften it into a recommendation — whether to run the other two is the user's call under the Review
Phase Protocol, and this line only records what this run did not cover.

Order by **tier first, then severity within the tier**, CONFIRMED before PLAUSIBLE (Precedence rule 1).
Mark every finding that is waiting on a higher-tier decision as `保留` and name what it waits on
(rule 2). Always state which gates reported and which are left to CI — silent omission reads as "covered everything" when it was not.

## Step 6 — Post Findings as Inline PR Comments (default; opt out with `--no-comment`)

By default, post the surviving **CONFIRMED + PLAUSIBLE** findings to the branch's PR as **inline review comments** — one per finding, anchored to its `path:line`, instead of a single wall-of-text comment. **Never post REFUTED.** The Step 5 local report is still produced regardless; this step is additive.

Only this skill's own findings are posted. `/test-review` and `/settle-comments` produce their own output for the user to act on, and nothing here reaches into them — posting another skill's findings under this skill's review would make one subject's audit look like it happened inside another's.

Skip this step entirely when:

- invoked with `--no-comment`, OR
- no open PR exists for the current branch (`gh pr view` returns nothing) — keep the local report only and optionally offer to open a PR.

Posting to GitHub is an outward-facing action, so confirm **once** before posting — show the count and the target PR (`AskUserQuestion`: 「<N> 件の指摘を PR #<番号> にインラインコメントとして投稿しますか？」/「投稿する」「投稿しない（ローカルレポートのみ）」).

### Procedure

1. Resolve PR number, repo, and the commit the comments anchor to:

   ```sh
   gh pr view --json number,url -q '.number'        # PR number
   gh repo view --json nameWithOwner -q '.nameWithOwner'
   git rev-parse HEAD                                # anchor SHA
   git rev-parse @{u}                                # pushed head — warn if it differs from HEAD
   ```

   The anchor commit MUST be the commit pushed to the PR. If local `HEAD` ≠ `@{u}`, warn the user to push first (the API rejects comments whose `commit_id` is not on the PR).

2. Decide which findings can be inline. A GitHub inline comment must target a line present in the PR diff. Parse the diff hunks (`gh pr diff <PR> --patch` or `git diff <base>...HEAD`):
   - `(path, line)` inside an added/context hunk → inline comment, `side: "RIGHT"`.
   - `(path, line)` on a removed line → inline comment, `side: "LEFT"`.
   - Off-diff (the reviewer referenced unchanged context) → **cannot** be inline; fold it into the review summary `body`.

3. Build one review and post all comments atomically (a single review, not N standalone comments):

   ```sh
   gh api --method POST repos/<owner>/<repo>/pulls/<PR>/reviews --input payload.json
   ```

   `payload.json`:

   ```json
   {
     "commit_id": "<SHA>",
     "event": "COMMENT",
     "body": "🔎 impl-review (reviewer: <model> + <Codex <codex-model> / Codex 未実行・失敗・時間切れ>) — CONFIRMED <n> / PLAUSIBLE <m>\n\ndiff 外で行アンカー不可の指摘:\n- <path>: <要約>",
     "comments": [
       {
         "path": "<file>",
         "line": <n>,
         "side": "RIGHT",
         "body": "🔎 [CONFIRMED · high] <問題の要約>\n\n根拠: <...>\n修正案: <...>\n由来: <レンズ名 / Codex / 両方>\n検証: <verifier 判定>"
       }
     ]
   }
   ```

   Use `event: "COMMENT"` — this is an advisory review, never `REQUEST_CHANGES` / `APPROVE`. Prefix every comment body with `🔎 impl-review` (or the `🔎 [verdict · severity]` tag) so the posts are distinguishable from human review.

4. Robustness: if the API rejects the batch (422 — a line is not in the diff), move the offending comment(s) to the summary `body` and retry. Report afterward what was posted inline vs. summarized — never silently drop a finding.

## Do / Do NOT

- ✅ Guarantee reviewer model ≠ implementer model (user selects it in Step 0; warn + confirm if they pick the implementer's model).
- ✅ Rank findings by tier (Precedence): order the report by tier, hold lower-tier findings that wait on a higher one, fold duplicate facts into the higher tier's framing, and ask the user when a lower-tier finding looks critical enough to outrank the tier above it.
- ✅ Run finders concurrently (one message, multiple `Agent` calls) — `adversarial-reviewer` for every lens except `doc-accuracy`, which runs on `doc-reviewer` — and launch the Codex reviewer (Step 2a) in the same message.
- ✅ Count findings by origin (Claude のレンズ / Codex / 両方), and state on the `Codex:` line which model ran and why — or why it did not run.
- ✅ Independently verify every finding before reporting; drop REFUTED.
- ✅ Read the results of the gates that match the areas touched from CI, put them in **exactly as they themselves reported**, and write 「CI で確かめる」 for a gate with no result yet. Put failed gates before the findings.
- ✅ State on the `未監査の観点:` line of every report that the tests and the comment stock were not audited here.
- ✅ By default, post the CONFIRMED + PLAUSIBLE findings to the branch's PR as inline review comments (Step 6); suppress with `--no-comment` or when no open PR exists.
- ✅ Confirm once before posting to the PR (outward action); anchor each comment to its `path:line`, fold off-diff findings into the review summary.
- ❌ Post REFUTED findings, or use `REQUEST_CHANGES` / `APPROVE` — the posted review is advisory `COMMENT` only.
- ❌ Mutate source at all — every lens reports, the user fixes.
- ❌ Grow a lens that audits the tests or the comments, or invoke `/test-review` or `/settle-comments` from here.
- ❌ Write "it should pass" for a gate nobody ran, or report a gate's verdict through a filter that drops lines or counts.
- ❌ Order the report by severity alone, report one fact as two findings from two tiers, let a lower-tier lens raise a higher finding's severity, or silently reorder the tiers when a lower finding looks critical — present both and ask.
- ❌ Let a reviewer run on the same model as the implementer.
- ❌ Adopt a Codex finding without `review-verifier`, show Codex a tree that contains `tmp/`, or drop a failed / timed-out Codex run silently.
- ❌ Report speculative style nits as findings, or pad the list to look thorough.

## Checklist

- [ ] Scope confirmed via `AskUserQuestion`; base ref resolved.
- [ ] Reviewer model selected in Step 0 and verified ≠ implementer model (warn + confirm if same).
- [ ] Codex model recommended from the change with a reason (or taken from `--codex-model`); Step 2a run on a tree taken out by `git archive` (no `.git`, no `tmp/`) that was removed afterwards — or its absence / failure reported.
- [ ] Finders fanned out concurrently via `adversarial-reviewer` (including `gate-discipline` / `declaration-drift` according to the areas touched) and, when documents were touched, `doc-reviewer` (`doc-accuracy`) — no test lens, no comment lens.
- [ ] Duplicate facts folded into the higher tier; report ordered by tier then severity; lower-tier findings waiting on a higher one marked `保留`.
- [ ] Every finding independently verified — Codex's included; REFUTED dropped (count kept, by origin).
- [ ] Put the CI results of the gates of the areas touched in the report (failed gates before the findings), and 「CI で確かめる」 for those with no result yet.
- [ ] No other skill invoked from this run.
- [ ] Single Japanese report: CONFIRMED → PLAUSIBLE, gate results and gates left to CI stated explicitly, `未監査の観点:` line present.
- [ ] Unless `--no-comment` / no PR: confirmed once, then posted CONFIRMED + PLAUSIBLE as inline PR comments (off-diff → summary body); REFUTED excluded; `event: COMMENT`.
