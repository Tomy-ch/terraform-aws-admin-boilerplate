---
name: test-review
description: >-
  Independent quality review of the tests that pin this repository down — the Go tests under `scripts/**` that hold the operations tooling, and the Terraform-side tests (`terraform test` / Contract / Policy) that hold `usecases/<use-case>/` — structural compliance, gate-degeneracy coverage (does a case assert an error when the tool has nothing to inspect?), semantic quality (weak assertions, message-instead-of-sentinel, over-stubbing), branch x meaning completeness read from the subject source, and symbols with no test at all. Defaults to the changed test files; branch-vs-base or specific paths are selectable at the start; an additional Codex CLI reviewer reads committed content only, so it runs on those two scopes (`--codex-model <model>` presets its model, `--codex-model none` disables it). Read-only — it reports and the user fixes. Use it after writing or changing tests, before a PR, or whenever someone asks 「テストをレビューして」「このテストで十分か」「テスト観点が足りているか」. The only owner of the test viewpoint: `/impl-review` is the peer asked for separately under *Review arrangement* in `AGENTS.md`, `/settle-comments` runs as the last step of implementing rather than as a review, and none of them chains another. Do NOT use it to review implementation code (`impl-review`) or to judge comments (`settle-comments`).
---

# Test Review

Adversarial, low-bias review of Go test files. Read-only — surfaces what looks broken / under-tested / over-tested, and the user decides how to act.

## Why this skill exists

The tests in this repository protect **gates**, not features.

> When a checker stops checking, what gets reported is green, not an error.
> ([ADR-0702](../../../docs/adr/0702-repository-operations-substrate.md) decision 16)

So "the tests passed" is not evidence that "the tool works". If a test does not assert an error on
**degenerate input** — zero targets, an unreadable file, syntax that cannot be parsed — the tool
returns green on the day it stops checking. Finding that is the main purpose of this skill.

## When to Use

- Before a commit / PR, on the `*_test.go` files in the change.
- Right after adding a new operations mechanism (`scripts/<tool>/`). ADR-0702 decision 16 requires tests to exist,
  but **existing and failing the state where checking stopped are two different things**.
- When coverage is high but regressions slip through. That is the sign of tests that comply structurally but carry little meaning.
- As a standalone audit of a specific package.

Do NOT use this skill for:

- Reviewing implementation code — `/impl-review`.
- Judging comments — `/settle-comments`.
- Applying fixes — this skill edits no file. It reports, and the user fixes.
- **Running** tests — that is the job of `make go-test` / `make go-test-cover`. This skill reads the tests as written.

## What This Skill Reads / Writes

**Reads (always)**:

- The **Test Strategy** section of [`scripts/README.md`](../../../scripts/README.md) — the canonical source of this repository's
  test viewpoints. There is no layer README; this section is the only owner. **Do not duplicate this section
  by hardcoding it** (it drifts the moment the document moves). Read it at run time and apply the viewpoints it holds.
- [`docs/adr/0702-repository-operations-substrate.md`](../../../docs/adr/0702-repository-operations-substrate.md)
  decisions 13-17 — the discipline of checks and the requirements on tests. The basis of the viewpoints is here.
- [`docs/adr/0401-testing-policy.md`](../../../docs/adr/0401-testing-policy.md) — the table of layers and responsibilities.
  It owns the viewpoints when the target is a test on the `usecases/**` / `modules/**` / `env/**` side.
- The target `*_test.go` files.
- The corresponding subject (the `.go` file in the same package without `_test`). **The two code-origin lenses (Lens 4 / Lens 5)
  cannot work without it.**
- `.claude/skills/impl-review/references/codex-reviewer.md` and `.claude/skills/impl-review/references/codex-run.md` — the procedure for the Codex stage (Step 2a). It is shared with `/impl-review`
  and lives under that skill.
- Sibling tests in the same package — the reference for established patterns (helper signatures, how fixtures are built,
  how external commands are substituted).

**Writes**: no file tracked by the repository. The output is a Japanese report rendered into the conversation.
Only the Codex stage (Step 2a) puts its instructions, results and logs under the gitignored `tmp/skills/reviews/codex/`,
and creates a temporary tree extracted with `git archive` outside the repository, then deletes it.

**Never touches**: test files / subjects / generated artifacts / anything under `.claude/`.

## Two areas, one viewpoint owner each

The tests in this repository fall into two areas, and **each has a different canonical source of viewpoints**. Settle first which one you are looking at.

| Area | Target | Canonical source of viewpoints |
| --- | --- | --- |
| Operations mechanisms | `scripts/**/*_test.go` | [`scripts/README.md`](../../../scripts/README.md) Test Strategy section, [ADR-0702](../../../docs/adr/0702-repository-operations-substrate.md) decisions 13-17 |
| Infrastructure | `usecases/<use-case>/tests/**`, `usecases/<use-case>/reference/**`, `env/**`, `*.tftest.hcl`, Policy Test | the layer table in [ADR-0401](../../../docs/adr/0401-testing-policy.md) decision 4, [ADR-0402](../../../docs/adr/0402-policy-test-scope-and-verification.md) |

**The infrastructure-side lens looks at layer assignment.** ADR-0401 decision 4 assigns a detection means to each failure mode,
and which layer a test belongs to is not the author's preference.

| Layer | Failure mode it detects | Real AWS |
| --- | --- | --- |
| Static Analysis | syntax and formatting, known misconfigurations, violations of this repository's conventions | not needed |
| Contract Test | unintended changes to the schema of public `variable` / `output` | not needed |
| Policy Test | violations of security / reliability invariants | not needed |
| Unit Test | errors in logic that derives configuration from inputs | not needed |
| Integration Test | coupling between resources, constraints on the AWS API side | needed |
| E2E Test | behavior from the user's point of view, effectiveness of permission boundaries | needed |

What the infrastructure side also looks at:

- **Layer mix-ups.** Is a failure mode that can be detected without real AWS placed in Integration / E2E
  (ADR-0401 decisions 5-6, ADR-0501 decision 30)? Conversely, does a test believe it detects in Unit a failure
  that only appears in coupling between resources?
- **Is the success of `terraform plan` used as the basis for correctness** (ADR-0401 decision 1)?
- **Is each example referenced from a test** (decisions 11-13)? An example nobody references is
  neither documentation nor a fixture.
- **Is each security invariant implemented as a Policy Test** (decisions 18-20)? **An invariant that depends on visual
  checking during review cannot be treated as "guaranteed".** If a README or ADR states an unimplemented invariant
  as a guarantee, that is a finding (ADR-0701 decision 12).
- **Can the configuration detect a failed teardown** (decisions 14-16)? For a test that uses real AWS, the absence of a means
  to identify leftover resources is a finding.
- **The boundary between Security and Policy** (ADR-0402 decisions 1-3) — it splits on "can this rule be written only by reading
  this repository's ADRs?". A rule that can be written without reading them, sitting on the Conftest side, belongs to the Security tools (ADR-0501 decision 6).
  If a check that **any one** of the tools already has as a default rule is written again as a Policy, remove the Policy side (decision 3).

**If you touched `usecases/<use-case>/`, that use case's `docs/adr/` is also a source of viewpoints**
(ADR-0001 decisions 12-14). Do not judge by reading only the root ADRs.

## First Step: Resolve Scope

`AskUserQuestion`:

- Question: 「test-review の対象スコープを指定してください」
- Options (single-select):
  - 「変更ファイル（作業ツリーの差分, 推奨）」 — extract `*_test.go` from `git diff --name-only`.
    Include new additions (`--diff-filter=A`).
  - 「ブランチ base 比較」 — the base is the PR's `baseRefName` if a PR exists, otherwise `make -s base-branch`
    (which resolves the latest release line from the live state of `origin`). Do not use `gh repo view --json defaultBranchRef`
    — the GitHub default branch lags behind the live release line, and the review range silently widens
    by one generation.
  - 「特定パス / パッケージ（自由入力）」
  - 「キャンセル」

Codex reads committed content only. **For the default scope (the working-tree diff), do not add the Codex model
question**; before the question, say in one line 「Codex も走らせるなら commit してから起動し直す」. Ask for the Codex model before Step 2
only when the branch-vs-base comparison or a specific path is chosen. When to ask and when not to ask is owned by
`.claude/skills/impl-review/references/codex-reviewer.md` §1; how to pick the recommendation (a difficulty guide; in this skill it is decided by the area of the subject the tests pin)
and the shape of the options are owned by `.claude/skills/impl-review/references/codex-run.md` §2.

Flags:

- `--codex-model <model>` — fixes the Codex model for Step 2a and does not show the Codex question. With `none`, Step 2a does not run.

Which lenses run depends on whether the target is `scripts/**` or Terraform (`usecases/**` / `modules/**` / `env/**`). If both moved, run both and
**separate the areas in the report** — mixing findings whose canonical sources of viewpoints differ into one list makes it impossible to read
by which standard a finding was judged.

```sh
BASE=$(gh pr view --json baseRefName -q '.baseRefName' 2>/dev/null || make -s base-branch)
test -n "$BASE" || { echo "ベースブランチを解決できませんでした"; exit 1; }
git diff --name-only "origin/${BASE}...HEAD" -- 'scripts/**/*_test.go' '**/*.tftest.hcl' '**/*_test.rego'
```

If there is no target test file (Go tests, `terraform test`, Policy Test rego) at all, say so and stop. **To look at a subject that has no tests
yet, give its path as 「特定パス」** — the absence of `*_test.go` is exactly the subject of Lens 5,
and Lens 1-3 have nothing to read against it.

Resolve the subject for each target. For Go, it is the file in the same package whose basename is the test's without `_test`.
For `*.tftest.hcl`, it is the root / module that is the parent of the `tests/` holding it. For a rego test, it is the policy in the same directory
without `_test`.

## Step 1. Read Context

For each target:

1. If `scripts/**` is a target, read the Test Strategy section of `scripts/README.md` and ADR-0702 decisions 13-17 (once each).
2. If `usecases/**` / `modules/**` / `env/**` is a target, read ADR-0401 decisions 4-20, ADR-0402, and
   `usecases/<use-case>/README.md` and `usecases/<use-case>/docs/adr/`.
3. Read the subject.
4. Read the sibling tests in the same package.

For a target that neither canonical source covers (outside both areas), there is no baseline for comparison. In that case **state so explicitly**
— when a lens with no baseline reports "nothing found", it is read as a pass.

## Step 2. Fan Out Five Adversarial Reviewers

Start five `adversarial-reviewer` agents **concurrently** (`subagent_type: adversarial-reviewer`, default `sonnet`
= if the implementer is Opus, reviewer ≠ implementer holds. The orchestrator may override the model).

Two of the five are **code-origin (subject-origin)** — they start reading from the subject, not from the test file, so
**code elements with no test at all come into view**. Lens 5 (does a `TestXxx` with the conventional name exist) and
Lens 4 (within functions that have tests, is each branch reached and its specific outcome asserted). The other three
(Lens 1 / 2 / 3) start reading from the test file or the conventions. This code-origin pair catches "reachable but unverified code",
which a reading that starts from the test file structurally cannot see.

**In the same message, start the Codex of Step 2a in the background.**

Give each subagent the same Step 1 context bundle (the Test Strategy section, ADR-0702 decisions 13-17, the target tests,
the subject, the sibling tests), and vary only the lens prompt.

### Lens 1: Structural Compliance

Check compliance with the mechanical conventions the Test Strategy section of `scripts/README.md` imposes. Apply what you read at run time,
and keep no copy here. What the section imposes at present:

- `main` only assembles arguments and calls `run`, and impure dependencies (working directory, HTTP
  client, time, command runner) are arguments of `run`. **Making branches reachable from tests** is the purpose of this split,
  so a test that does not reach `run` is a structural violation.
- `t.Parallel()` is declared per case. It is known that a case using `t.Setenv` is incompatible with it,
  and **this is solved by per-case declaration, not by a workaround**. Removing `t.Parallel()` wholesale from the parent is a violation.
- Subcases are inside `t.Run` (no bare assert outside `t.Run`).
- Case names are in Japanese.
- Error asserts use `require.*`, and asserts on terminal values use `assert.*`.
  `require.NotNil` / `require.True` are correct **only when the following code would panic / become meaningless
  without them**. A `require.NotNil` on a value nobody uses afterwards is terminal, so it goes to `assert.*`.
- Failure modes are package-level sentinels, and the tests reach them with `require.ErrorIs`.
- Fixtures are under `t.TempDir()` and do not read the repository's real files (ADR-0702 decision 17).
  **Even one test that reads real files is a violation**. It starts passing or failing depending on today's repository contents.
- The outside world (`git` / `docker` / `gh` / registries) is substituted at its boundary.

**A table-driven `for` loop is not a violation in this repository.** Do not bring in conventions from elsewhere.
What you look at here is only whether the loop **folds cases into one `t.Run` so that you cannot tell which case
failed**.

Output: a list of findings, each with `file:line` and the violated convention.

### Lens 2: Degenerate-Input Coverage (specific to this repository, most important)

**This lens is the reason this skill exists.** When the subject is a gate, check whether a corresponding case exists for
"pin down degenerate input, not only violations" in the Test Strategy section.

For each input path of the subject, does each of the following degenerate forms have a **case that asserts an error**:

| Degenerate form | What happens without a corresponding case |
| --- | --- |
| The scan result is **zero items** | "the gate came off" and "it passed" cannot be told apart (ADR-0702 decision 13) |
| The target file cannot be read / does not exist | the target range shrinks silently |
| Syntax that cannot be parsed (YAML in another notation, quoted keys, flow style, broken TOML) | what is missed is reported as a pass (decision 14) |
| The extracted count disagrees with the count from an independent path | nobody notices when the extractor breaks (decision 15) |
| The declaration has **an entry that matches nothing** | a bypass to a target that no longer exists stays forever (decision 18) |

If any of these has no corresponding case, raise a **退化入力未固定** finding → severity **修正必須**.
Attach the `file:line` of the relevant input path of the subject and the proposed `t.Run` case name.

**"The tests pass, so it is fine" is not a refutation.** What this lens looks for is exactly the path by which
the check stops seeing anything while the tests keep passing.

Output: for each degenerate form, whether it is covered, the subject's `file:line`, and the proposed case name.

### Lens 3: Semantic Quality

Check whether the asserts actually carry meaning, with the Test Strategy section as the SSOT. Apply what you read at run time,
and do not hardcode a catalog of anti-patterns here. What the section imposes at present:

- **An assert that looks only at the message.** When a substring assert is the sole means of checking,
  changing only the wording silently turns it into a test that passes for a different error. If there is no `require.ErrorIs`
  on a sentinel beneath it, that is a finding.
- **A window with only one side.** For something compared with a threshold (days, digits), the cases are not a pair of
  the boundary value itself and the value just before it. A single case with room inside cannot tell `>=` from `>`.
- **Excessive stubbing.** The outside world is substituted right next to the decision, not at its boundary. The argument list
  the tool assembled stops being under test.
- **A skip passes as a run.** `t.Skip` is invisible in the default output and leaves green with fewer checks than reported.
  A skip without an environment variable that turns the skip into a failure (the `REQUIRE_SHELLCHECK` type) is a finding.
- **No assert on file contents after a failure.** For a tool that rewrites, the test asserts only that an error was returned
  and does not check that the working tree is untouched.
- **The output itself is the contract, but the output is not asserted.** A drift list, a `::warning::` annotation.
- A test name promises more than its asserts.

Output: `file:line`, the violated viewpoint, and one sentence on why the assert is weak.

### Lens 4: Viewpoint Gap — Branch × Meaning Completeness (subject-origin)

Read the subject and build a two-axis completeness matrix for each function and method. Coverage ≠ completeness of meaning: a branch
can be executed by a case that asserts nothing about the property that distinguishes that branch from the others.

**Division of work with Lens 5**: Lens 4 looks **inside** symbols that already have a `TestXxx`. "A symbol
has no test at all" is a **Lens 5 finding**, and do not re-list here the branches of a symbol Lens 5 already raised
(it is one gap, not N).

**Axis A — branch coverage**: each logical branch of the subject is reached by at least one case.

- The positive and negative sides of each conditional branch each have a case.
- Each declared or returned sentinel (`errXxx`) has a case that reaches it.
- A constrained value has a boundary pair (the boundary itself / just before it).
- A constructor that rejects zero values or nil has a case that rejects them.
- **Branches on an external command's exit code** (the path where `Run()` returns non-zero) have a case. These can be reached
  with a script placed at the front of PATH, so they are not "impossible to reproduce".

An uncovered branch is **分岐未カバー** → severity **追加検討**. Give the subject's `file:line` and the proposed
`t.Run` case name, assign a **criticality (1-10)** by production impact, and sort in descending order:
9-10 the gate stops seeing anything / exposure of secrets / an irreversible operation · 7-8 a wrong verdict (fails what should
pass, passes what should fail) · 5-6 a minor edge · 3-4 a nice-to-have for completeness · 1-2 optional.
**Do not assign criticality to structural compliance (修正必須)** — that is always fixed now.

**Axis B — meaning coverage**: the case for each covered branch asserts the outcome **specific** to that branch.

- An error branch asserts a specific sentinel with `require.ErrorIs` (not only `require.Error`).
- A success branch asserts a result value or state that distinguishes it from the other branches (not only `require.NoError`).
- A branch that rewrites asserts the file contents after the rewrite (not only that the call returned).
- A boundary case asserts **different outcomes on the two sides** of the boundary (not only the accepting side).

A branch that is covered but does not assert its specific outcome is **分岐カバー済み・意味未検証** → severity **再考**.

### Lens 5: Subject Symbol Completeness (subject-origin)

Start reading from the subject. Its single job is to answer "does a test exist at all" against the subject's table of public symbols.
A reading that starts from the test file (Lens 1) can judge only the `TestXxx` it finds. A symbol with zero
tests is invisible from there — that blind spot is where reachable but unverified code leaks.

1. **Build the symbol table.** From the subject (a `.go` file that is neither generated nor `*_test.go`), list the symbols
   that are expected to have tests: public functions, methods and constructors, and unexported package-level functions that have branches.
   ADR-0702 decision 16 covers "check logic" as a whole, so a pure function called from `run` is in scope even
   when unexported.
2. **Match each symbol to a `TestXxx`.** One whose body is only `t.Skip` counts as satisfied only when its reason states "why it cannot be
   verified". A skip that says "another test covers it" is
   **unsatisfied** — it stays green after that other test shrinks.
3. **Raise each unsatisfied symbol** as **シンボル未カバー** → severity **補完推奨**. Attach `symbol @ file:line`,
   the proposed `TestXxx` name and outline, and the same **criticality (1-10)** as Lens 4 Axis A, and sort in descending order.

## Step 2a. Codex reviewer (a model from another company, concurrent)

Add a model from a company other than the implementer's as a finder, to reduce overlapping bias. Follow
`.claude/skills/impl-review/references/codex-reviewer.md` (how to pass the diff and viewpoints, how to handle findings, how to count origins) and the
`.claude/skills/impl-review/references/codex-run.md` it points to (extracting the tree, starting and timing out, cleaning up). This skill decides only the following three things.

- **Target of the diff**: the target test files resolved by the scope, and their subjects. Do not pass the whole diff.

- **Sections filled in as viewpoints**: this document's `## Two areas, one viewpoint owner each` section and the sections that start with `## Step 2.` (Lens 1-5).
  Do not copy the Test Strategy section or the ADRs — have Codex read them itself inside the tree (the sections name where they are).
- **Failure scenario**: 「そのテストが欠けていると、何が黙って緑になるか」.

## Step 3. Verify Each Finding

Assign each Codex finding to the lens it falls under, then put it through the same dedup as the Claude finders' findings
and pass it to the verifier the same way (`.claude/skills/impl-review/references/codex-reviewer.md` §4).

Pass each finding to an independent `review-verifier` subagent (`subagent_type: review-verifier`, default `sonnet`).
The verifier does not trust the finder and re-derives the conclusion from the code. If ambiguity remains, it assigns PLAUSIBLE / REFUTED,
not CONFIRMED.

- **CONFIRMED** — the convention violation / gap / weak assert is real and reproducible.
- **PLAUSIBLE** — plausible, but the verifier could not fully reproduce the chain of reasoning.
- **REFUTED** — there is a counter-proof (the quoted line was a comment, the assert was sufficient in context, and so on).

Run verification concurrently across findings. Drop REFUTED from the report (keep only the count in the summary — so the user
knows the noise floor).

## Step 4. Synthesize Report

One report in Japanese.

```text
# Test Review レポート

対象: <スコープ + ファイル一覧>
区分: 運用機構（scripts/**）/ インフラ（usecases/** / modules/** / env/**）—— 走らせた区分だけを挙げる
レンズ: 構造準拠 / 退化入力 / 意味的品質 / 観点ギャップ(branch×meaning) / シンボル網羅
      （インフラ区分は上記に加えて 層の割当 / Policy invariant の実装有無 / example の参照）
Codex: <model>（<推奨の理由 / 呼び出し側の指定>） / <完了・指摘 n 件 | 未実行（理由） | 失敗（理由） | 時間切れ>
finder の由来: Claude のレンズ <a> 件 / Codex <b> 件 / 両方 <c> 件（dedup 後）
verifier 通過: CONFIRMED <n> 件 / PLAUSIBLE <m> 件 / REFUTED <k> 件（フィルタ済み。それぞれ由来別の内訳を添える）
未監査の観点: 実装（/impl-review）・コメント（/settle-comments）は本スキルの対象外

## サマリ
- 修正必須: <件数>
- 補完推奨: <件数>
- 再考: <件数>
- 追加検討: <件数>

## 退化入力（修正必須）
- [<severity>] <subject file:line> — <退化形>に対応するケースが無い
  - このまま壊れると: <検査が何も見なくなる経路の一文>
  - 提案: t.Run("<case name>", ...)
  - 出典: `scripts/README.md` Test Strategy / ADR-0702 決定<n>
  - verifier: CONFIRMED / PLAUSIBLE

## 構造準拠（修正必須）
- [<severity>] <file>:<line> — <違反した規約>
  - 詳細 / 出典 / verifier

## シンボル網羅（補完推奨・criticality 降順）
- シンボル未カバー: <symbol @ subject file:line>（対応する TestXxx 皆無）
  - criticality: <1-10> — 未検証で壊れた場合のリグレッション: <一文>
  - 提案: func Test<Symbol>(t *testing.T) — 骨子
  - verifier: CONFIRMED / PLAUSIBLE

## 観点ギャップ: 分岐網羅（追加検討・criticality 降順）
- 分岐未カバー: <subject file:line の分岐>
  - criticality / 提案するケース名 / verifier

## 観点ギャップ: 意味網羅（再考）
- 分岐カバー済み・意味未検証: <subject file:line> を <test file:line> がカバーするが固有 outcome 未 assert
  - 不足アサーション / verifier

## 意味的品質（再考）
- [<severity>] <file>:<line> — <弱い assert / 過剰なスタブ / 見えない skip>
  - 詳細 / verifier

## 補遺
- <レビュー過程で気付いた Test Strategy 節の補完候補 / ADR の改訂候補>
- <他スキルが所管する観点として気づいた点。所管スキル名を添える>
```

**Put degenerate input first.** It is the most expensive defect in this repository, and the order says so.

On the `verifier:` line of each finding, add `由来: <レンズ名> / Codex / 両方`. Write the `Codex:` line even in a run where Step 2a
did not run — without it, the report is read as if a model from another company also looked.

The `未監査の観点:` line is mandatory, and it is not boilerplate. This skill audits only one of the three review subjects.
A report that does not say so is read as a complete review by anyone who did not run it.

Severity mapping:

- **修正必須** (Lens 1 structural compliance / Lens 2 degenerate input) — a violation of the discipline of `scripts/README.md` Test Strategy and ADR-0702.
  CONFIRMED → 修正必須, PLAUSIBLE → 確認推奨.
- **補完推奨** (Lens 5) — a symbol has no test at all. CONFIRMED → 補完推奨, PLAUSIBLE → 確認推奨.
- **再考** (Lens 3 / Lens 4 Axis B) — passes but reveals little. CONFIRMED → 再考, PLAUSIBLE → 補強候補.
- **追加検討** (Lens 4 Axis A) — a proactive proposal for an uncovered branch found by reading the subject.

## Step 5. Next-Action Suggestion

At the end of the report, give one concrete next step:

- If there is a 「修正必須」 → add the corresponding case. **A degenerate-input finding often needs a case that can be written
  in one line** (pass a directory with zero targets via `t.TempDir()` and write `require.ErrorIs`).
- If there are only 「補完推奨」「追加検討」 → add the proposed cases.
- If zero remain after the verifier → say so explicitly (`「verifier 通過後 0 件です」`).

## Standalone by design

This skill is started on its own and is not called from inside another review skill. `/impl-review` audits the change
itself. The two are equal peers under the *Review arrangement* in `AGENTS.md`; each is
asked for separately, and neither delegates to the other. Comments are not a third peer — `/settle-comments` runs unconditionally
as the last step of implementing, so it is already done by the time a review is asked for.

The Codex stage (Step 2a) reads and uses the shared procedure documents placed under `/impl-review`. What is shared is the procedure,
not the subject — it does not start `/impl-review` and does not receive that skill's finder results.

When a review skill proposes running the next skill, the subjects stop being independently answerable, and degradation of one
question silently drops the other from every flow that passed through it.

It does not chain on the exit side either. The user reads the report and fixes by hand.

This makes the owner of the test viewpoint one. Lens 5 owns "a symbol has no test", and Lens 4 owns
branch × meaning; no lens outside this skill reports these.

## Constraints (Summary)

- ❌ Editing files (read-only).
- ❌ Running `make go-test` (this skill **reads** tests. Whether they pass is another target's job).
- ❌ Trusting finder output without verification — the verifier stage is mandatory.
- ❌ Hardcoding the viewpoints of the Test Strategy section or the catalog of semantic-quality anti-patterns here
  — the SSOT is `scripts/README.md`, read at run time.
- ❌ Bringing in conventions from other repositories. **A table-driven `for` loop is not a violation here.**
- ❌ Adopting a Codex finding without passing it through the verifier, letting Codex read a tree that contains `tmp/`, silently dropping a Codex failure or timeout.
- ✅ The verifier defaults to skepticism (when ambiguous, PLAUSIBLE rather than CONFIRMED).
- ✅ The default reviewer model is `sonnet`. The orchestrator may override it to keep reviewer ≠ implementer.
- ✅ The default scope is the changed files. Other scopes can be chosen.
- ✅ The final report is in Japanese, separated by lens, with severity tags. **Degenerate input comes first.**
- ✅ Criticality (1-10) is a production-impact sort key attached to Lens 4 Axis A and Lens 5 findings,
  and does not replace the lens-derived severity. Do not attach it to structural compliance or degenerate input.

## Checklist

- [ ] Resolved the scope (changed files / base comparison / explicit paths).
- [ ] Identified the subject for each target `*_test.go`.
- [ ] Read the Test Strategy section of `scripts/README.md` and ADR-0702 decisions 13-17 in Step 1.
- [ ] Ran all five lenses concurrently.
- [ ] Recommended the Codex model with a reason drawn from the content of the change (or followed `--codex-model`). Ran Step 2a in a tree extracted with `git archive` (no `.git` and no `tmp/`) and deleted it — if it did not run, reported why.
- [ ] Lens 2 matched the table of degenerate forms against each input path of the subject.
- [ ] Lens 5 built the symbol table before Lens 4's branch analysis ran, and zero-test symbols are not reported twice.
- [ ] Lens 4 ran both Axis A and Axis B.
- [ ] Every finding (Codex findings included) went through `review-verifier`. Dropped REFUTED and kept the counts by origin.
- [ ] The report is in Japanese, degenerate input comes first, and it has the `未監査の観点:` line.
- [ ] The next step is one concrete recommendation.
- [ ] Edited not a single file.
