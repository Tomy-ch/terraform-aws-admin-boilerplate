---
name: impl-review
description: >-
  Review implementation changes before commit or PR (「実装をレビューして」) for ADR conformance and placement, gate discipline, security, correctness, declaration drift and documentation accuracy (verify claims in changed documentation against the repository tree). Route test and comment audits to test-review and settle-comments.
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
- Auditing the tests (`$test-review`) — a peer, not a sub-step — or the comments (`$settle-comments`), which the implementation already settled before this review was asked for.

## Contract

| | |
| --- | --- |
| **Owns** | The change itself (adr-conformance / adr-placement / gate-discipline / security / correctness / declaration-drift / doc-accuracy) |
| **Never** | The test viewpoint (`test-review`) / the comment viewpoint (`settle-comments`) / invoking other skills |
| **Starts when** | A reviewable diff and its intent exist |
| **Stops when** | A tier 1 finding needs a human design decision |

## Core Idea — reviewer ≠ implementer

Use the read-only roles in `.codex/agents/adversarial-reviewer.toml`, `.codex/agents/doc-reviewer.toml` and `.codex/agents/review-verifier.toml`. Ask for scope and reviewer model together. Offer automatic selection of a model different from the implementer and the available reviewer models. Use the selection for every finder and verifier. If delegation is unavailable, perform each role in this session. Disclose any loss of independence and confirm before using the same model. Record the actual models and execution mode.

**This skill audits the change and nothing else.** It has no test lens and no comment lens, and it
invokes no other skill. Those are `$test-review`'s and `$settle-comments`'s subjects, each asked for and
run in its own right beside this one, per the Review arrangement in `AGENTS.md`. A review skill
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

Ask the user and wait for their selection. Stop on cancel. Default-detect scope by checking branch vs base; if there are unmerged commits, default to "changed files", otherwise "whole working tree / specific paths".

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

## Step 1 — Gather Context

Record the start of the review before gathering context.

```bash
make -s closed-loop-mark NAME=reviewStartedAt >/dev/null 2>&1 || true   # 窓に段を打刻する（ADR-0703 決定7）。失敗しても止めない
```

- Resolve the base ref and produce the review target: `git diff <base>...HEAD` (if uncommitted, check the diff against HEAD and the untracked target files),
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

Delegate each applicable lens to one role, and run them in parallel where possible. `doc-accuracy` uses the role in
`.codex/agents/doc-reviewer.toml`; every other lens uses the role in `.codex/agents/adversarial-reviewer.toml`. Apply the
reviewer model chosen in Step 0 to both, and hand every finding to the verifier of Step 3.

| Finder | Tier | Run when | What it looks at |
| --- | --- | --- | --- |
| `adr-conformance` | 1 | always | Whether the change violates a decision of the ADRs that own the areas it touches. **If it can be written without reading an ADR, it is not this lens's subject** |
| `adr-placement` | 1 | When `docs/adr/**` or `usecases/*/docs/adr/**` is touched | Whether the decision sits at the right tier, and whether the dependency direction stays root → use-case |
| `gate-discipline` | 2 | When `scripts/**` / `.makefiles/**` / `.github/workflows/**` is touched | Paths where a check **returns success with nothing to inspect**, swallowed return values, branches that silently narrow scope |
| `security` | 2 | always | Least privilege, credential paths, secret exposure, injection |
| `correctness` | 2 | always | Logic errors, boundaries, error handling |
| `declaration-drift` | 3 | When a declaration is touched | Whether every reader of the declaration follows it. Duplicated versions, patterns and allowlists |
| `doc-accuracy` | 3 | When documents (`**/README.md`, `docs/**`, `usecases/*/docs/**`; excluding `.claude/**` and `.codex/**`) are touched | Check the changed prose claims against the tree, and look for claims with no means of checking and for descriptions of tools that are not wired (ADR-0701 decisions 12 and 13) |

Every prompt must include: the lens name and its definition, the base ref, the changed-file list and the diff, and
**pointers to the ADRs that own the area** (`docs/adr/README.md` and the paths of the relevant ADRs).

Also give `doc-accuracy` the target documents and the line policy. For a diff target, it looks at the sentences that
contain changed lines; for explicit paths, at the whole document. The tree to check against is the working tree by
default; when a commit is specified, hand over the tree at that commit.
Limit the list of target documents to the English canonicals, and exclude the Japanese translations (`*.ja.md`) from the
list and from the diff handed to this lens.
`make doc-pair-lint` checks that the structure of a pair matches
(ADR-0701 decision 7). Semantic drift in a translation is checked by the side-by-side reading of `$canonicalize-doc` within the change that altered the translation.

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
`$test-review`, and one about a comment's content belongs to `$settle-comments`. If a lens surfaces
either in passing, say so in the 補足 section as an observation and name the skill that owns it.

## Step 3 — Adversarial Verify

Deduplicate by file, line and claim. Fold different descriptions of the same defect into the highest tier, citing the supporting lenses.
When `doc-accuracy` and `declaration-drift` return the same fact, merge them into one and treat it as a `declaration-drift` finding.

Give each finding and its base ref to a separate review-verifier with the selected model. Re-read the evidence and try to refute the failure path.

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
| `*.md` | `make ai-md-lint`; also `make ai-skill-lint` for `.claude/skills/**` or `.codex/skills/**` |
| `usecases/**` / `modules/**` | `make ai-ref-record-lint` |
| `usecases/**` / `modules/**` / `env/**` / `*.tf` | `make ai-tf-fmt-check` / `make ai-tf-validate` / `make ai-tf-test` / `make ai-tf-lint` / `make ai-trivy-config` / `make ai-checkov` / `make ai-kics` / `make ai-semgrep` / `make ai-tf-policy` |
| `.makefiles/terraform/**` / `scripts/terraform/tf-gates/**` / `scripts/terraform/tf-policy/**` | `make ai-tf-validate` (canary and main sweep) / `make ai-tf-policy` |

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
実行形態: <委任 / 同じセッションで役を実行>
ゲートの結果: <CI で読んだゲートと判定（head の SHA） / 手元で走らせたゲートと判定>
CI で確かめるゲート: <まだ結果の無いゲート。無ければ「無し」>
未監査の観点: テスト（$test-review）・コメント（$settle-comments）は本スキルの対象外

### CONFIRMED（要対応）
- [重大度] タイトル — path:行
  - 問題 / 根拠 / 修正案
  - 由来: <レンズ名>
  - 検証: verifier 判定（+ 該当すればゲートの出力）

### PLAUSIBLE（要確認・判断保留）
- ...

### 補足
- REFUTED: <n> 件（finder が挙げたが verifier が否定）
- 対象外のゲートと、その理由（触れていない区分 / 未配線）
- 他スキルが所管する観点として気づいた点（あれば。所管スキル名を添える）
```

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

End the review by gathering the verified findings into the Japanese report. Whether to post to the PR is the user's decision, and the user does the posting.

## Do NOT

- Do not report style nits based only on speculation. Do not pad the number of findings.
- Do not adopt a finding that has not been verified. Do not hand the contents of tmp/ to a reviewer, and state in the report any failure or timeout of a lens's reviewer.

Report only findings supported by concrete evidence. Stop for human judgment on tier 1 design decisions. Leave changes to source and live AWS or GitHub settings to the user.
