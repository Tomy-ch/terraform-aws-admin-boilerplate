---
name: scaffold-test
description: >-
  Generate a Go unit test file for an existing function / method under `scripts/`, following the viewpoints declared by the nearest ancestor README's Test Strategy section — which for this repository is `scripts/README.md`, the one place that owns them. One `TestXxx` per function or method: 1:1, no bundling. **Whether the frame exists is enforced by `make test-mapping` in pre-commit and CI** — a commit that lacks the frame does not pass. Whether the frame's content actually exercises its subject is invisible to the tool; `/test-review` Lens 5 audits that. Use it whenever a new or changed subject needs unit tests, or someone asks 「テストを書いて」「テストを追加して」. Read-only on implementation code — never edits the subject under test. Do NOT use it to review existing tests (`test-review`).
---

# Scaffold Test

Generate Go unit tests for an existing function or method. Take the style from the
*Test Strategy* section of `scripts/README.md` and from the existing `scripts/**/*_test.go` — per-case `t.Parallel()`,
nested `t.Run`, Japanese case names, and the outer grouping `正常系` / `異常系`.

**The tests in this repository guard gates, not features.** When a checker stops checking,
what gets reported is green, not an error (ADR-0702 decision 16). So the core of the generated tests is
not the cases that catch violations but **the cases that assert an error on degenerate input** — zero scan results,
an unreadable target file, unparsable syntax. A test that drops these keeps returning green for a tool
that has lost its target.

**A table-driven `for` loop is not a violation in this repository.** Do not bring in the conventions of the repository this skill was imported from
— `/test-review` Lens 1 says so explicitly, and existing tests actually use it
(`scripts/toolchain/tool-cooldown/outdated_test.go`, `scripts/toolchain/pin-images/main_test.go`). The only thing to check
is whether the loop **folds the cases into one `t.Run` so that you cannot tell which case failed**.

## When to Use

- When adding unit tests to a function or method whose implementation already exists and compiles.
- Right after adding a new operations mechanism (`scripts/<tool>/`). ADR-0702 decision 16 requires tests to exist.
- When `make cover-gate` fails (the floor is owned by `COVERAGE_THRESHOLD` in `.makefiles/go/test.mk`).
- When the behavior of a hand-fixed function has changed and the existing tests no longer reflect the intent.

Do NOT use this skill for:

- **Tests that need real AWS** — this matters only once a use case lands in `usecases/`, and the layer assignment is owned by ADR-0401 decision 4. This skill produces same-package unit tests.
- Rewriting an entire existing test file — this skill writes new tests. Do partial touch-ups by hand.
- Generating implementation code (it writes only the test file and does not edit the subject under test).
- Reviewing existing tests — `/test-review` owns that.

## What This Skill Reads / Writes

**Reads (always)**:

- The *Test Strategy* section of `scripts/README.md` — **the canonical source of viewpoints**. `/test-review` reads the same section to review, so the generating side and the auditing side stay symmetric. **Do not copy the list of viewpoints or anti-patterns into this skill** — the moment you copy it, this side stops moving when the section moves.
- [`docs/adr/0702-repository-operations-substrate.md`](../../../docs/adr/0702-repository-operations-substrate.md) decisions 13-17 — the basis for the viewpoints. In particular decision 13 (zero results is a failure), decision 14 (unparsable input is an error), and decision 17 (do not read the real tree).
- The subject's source file — signature, arguments, return values, error sentinels, same-package helpers.
- The nearest ancestor `README.md` that **actually has a Test Strategy section**, resolved by walking up (the heading wording varies by README — `Test Strategy` / `Test strategy` / `Testing Strategy` — so match by meaning, not by wording). Also read closer READMEs that have no such section. They own the naming, helpers, and invariants beneath them. **Resolve by walking, not by lookup** — the list below is a current snapshot of where the walk lands; a subtree missing from it is not "nowhere to walk" but "not written yet".
  - `scripts/README.md` for `scripts/**` — **currently this is the only one with a Test Strategy section**.
  - `usecases/<use-case>/README.md` — not created. Once created, it owns the viewpoints for that use case (ADR-0401 decision 4, ADR-0102 decision 2).
- Same-package sibling tests — the structural model for imports, helper signatures, fixture assembly, and how the outside world is substituted. If they conflict, the README wins.

**Writes (with confirmation)**:

- One test file next to the subject under test. Its name is `<subject>_test.go` (`<subject>` is the source basename without `.go`). If it already exists, do not rewrite it; append a new `TestXxx` — ask first.

**Triggers (via `make`)**:

- `make ai-go-fmt` — formats the generated test file.
- `make ai-go-test` — runs the generated tests.
- `make ai-go-test-cover` + `make ai-cover-gate` — checks whether total coverage has fallen below the floor.

**Never touches**:

- The subject's source file (`<subject>.go`).
- Generated content (terraform-docs generated regions, `*-pin.toml`, inline blocks in workflows).
- Test files in other packages.

## First Step: Resolve Target

The first action is `AskUserQuestion`:

- Question: 「テストを書きたい対象を指定してください」
- Options (single-select):
  - 「対象ファイル全体」 — free-text path. Enumerate the file's top-level functions and methods, and generate one `TestXxx` for each.
  - 「ファイル内の特定関数 / メソッドのみ」 — free-text `<file>:<symbol>`. Generate only that one.
  - 「キャンセル」.

After resolving, apply the walk-up rule above to the path to determine the owner of the viewpoints (do not match
against a fixed prefix list). Keep the resolved README for the later steps.

If the target file does not exist, abort and ask for the path to be confirmed.

## Step 1. Read Context

1. Read the resolved README. It is canonical for naming, helper style, and conventions specific to its subtree.
2. Read every `*_test.go` in the target package. Extract:
   - The signatures of top-level test helpers.
   - The fixtures conventionally declared at the top of a `TestXxx`.
   - The assert style and the import set actually in use.
   - **How the outside world is substituted** — shell scripts placed at the front of `PATH`, `httptest` servers, `runner` seams.
3. Read ADR-0702 decisions 13-17 once. The basis for degenerate input, sentinels, and fixture location is there.

If sibling tests and the README conflict, the README wins.

## Step 2. Test-Perspective Subagent

Hand the enumeration of viewpoints to a subagent (`subagent_type: general-purpose`) before generating a single line of code.
This step is mandatory; do not fold it into the main body — viewpoints derive from the Test Strategy section and the
subject's signature, not from pattern matching on this skill's memory.

**This skill holds no seed list of viewpoints.** Viewpoints are the README's responsibility; defer to what
the README says today. When the README moves, the viewpoints move, and no skill edit is needed.

What to put in the prompt (in Japanese):

- The subject's signature and doc comment.
- **The full text of the Test Strategy section** read in Step 1 (verbatim, headings included). The subagent's job is to map
  those headings to concrete viewpoints for this subject.
- **The degenerate-input table** (ADR-0702 decisions 13-15). For each input path of the subject, have it ask whether each of the following has
  a **case that asserts an error**: zero scan results / the target file is unreadable or missing / unparsable syntax /
  the extracted count diverges from an independent path / the declaration has an entry that matches nothing.
- The sibling test style observed in Step 1 (as a secondary reference).

Expected return: a list of `TestXxx → t.Run(正常系) → t.Run(case)` / `t.Run(異常系) → t.Run(case)`.
Each case carries a note on which item of the Test Strategy section (or which form of degenerate input) it traces back to.

Fallback behavior:

- **The walk-up reaches the repository root without finding a Test Strategy section** — present it to the user as
  a gap (「`<walked-paths>` のいずれにも Test Strategy 節がないため、sibling テストの
  様式と ADR-0702 決定13-17 からフォールバックで観点を導出しています。README を補完する余地が
  あります」). **Name the READMEs walked** — so that it is visible where a section is needed.
- If the subagent returns no viewpoints, fall back to the minimum default (one 正常系 case + one 異常系 case) and warn.

## Step 3. Plan the Test Structure

Rules for mapping viewpoints to a concrete test file skeleton.

1. **One `TestXxx` per function or method.** An exported function `Foo` gets `func TestFoo(t *testing.T)`
   or `func Test_Foo(t *testing.T)`. An unexported `parseVersion` gets `func Test_parseVersion(t *testing.T)`
   (that one form only). A method `(*Client).Fetch` gets `func TestClient_Fetch(t *testing.T)` or
   `func Test_Client_Fetch(t *testing.T)`. **An exported subject may use either form, but never create more than one
   `TestXxx` for the same subject.** The exported functions in `lib/` consistently use the `Test_` form.
   - **It also works in reverse — every exported function and method has its own `TestXxx`, and 1:1 takes
     precedence over "avoid weak tests".** Do not delete a frame because its asserts are thin for now.
     A frame left in place is where a meaningful test lands later. Other tests passing through the subject indirectly
     is no reason for the frame to be absent.
   - **Do not fold the verification of one subject into another subject's `TestXxx`** — it muddies the responsibility
     of the test it is folded into. **Calling** a constructor as a fixture is not folding (adding asserts about
     the constructor itself is folding).
2. **Never bundle several subjects into one `TestXxx` — 1:1, no exceptions.** The only exemption is a **subject that
   cannot be verified and cannot be reached** (such as a helper whose failure path calls `tb.Fatalf`); even then, declare the
   `TestXxx` with the conventional name and write `t.Skip("<why-it-cannot-be-verified>")`. **"Another test covers it" is not an exemption** —
   it stays green after that test shrinks.
   **`make test-mapping` checks whether the frame exists** (pre-commit in `.lefthook.yaml` and
   `.github/workflows/go-test.yaml`). The tool's doc comment owns the details of the judgment; do not copy them here.
   **The tool accepts the same range as rule 1.** For an exported subject it passes when **exactly one** of `TestFoo` and `Test_Foo`
   (for methods, `TestT_Bar` and `Test_T_Bar`) exists; having both is a violation.
   For an unexported function it accepts only `Test_foo`. **Types are out of scope**; the tool looks only at functions and methods.
   The tool also inspects the `t.Skip` above (the reason is not empty, and it does not name another test).
   **Two things remain invisible to the tool** — whether the verification of one subject is folded into another subject's `TestXxx`,
   and whether the asserts actually exercise that subject's decisions. `/test-review`
   Lens 5 (symbol coverage) audits them; the writer keeps them at generation time.
3. **The two outermost `t.Run` groups are only the literals `正常系` and `異常系`.**
   - Use `t.Run("正常系", ...)` / `t.Run("異常系", ...)` as is. They are those exact words, not prefixes.
   - **Forbidden form**: a top-level `t.Run("正常系_ケース名", ...)`. It mixes the group axis (正常系 / 異常系) with
     the case-description axis.
   - **Correct form**:

     ```go
     t.Run("正常系", func(t *testing.T) {
         t.Parallel()
         t.Run("宣言どおりなら差分なしで返す", func(t *testing.T) { ... })
     })
     t.Run("異常系", func(t *testing.T) {
         t.Parallel()
         t.Run("走査対象が0件ならエラーを返す", func(t *testing.T) { ... })
     })
     ```

   - Each group calls `t.Parallel()` right after it opens. If it reads better, nest further inside
     a group.
   - At most one `正常系` and at most one `異常系` per `TestXxx`. If only one side exists, do not add the other
     — do not create an empty group.
4. **Every `t.Run` calls `t.Parallel()` as its first statement.** Cases that use `t.Setenv` are known to be incompatible
   with that; **resolve it with a per-case declaration, not a workaround** (Test Strategy section). Only a block that
   shares and mutates a pointer with other cases keeps its outer `t.Run` serial, and **states why in a comment
   above the block** (`-race` catches violations). The cases inside a serial block still call
   `t.Parallel()`.
5. **Case names are Japanese and carry no `正常系_` / `異常系_` prefix.** The outermost level is the literal
   `正常系` / `異常系`; inside it, a free Japanese sentence states the input class and the expected result
   (「`<input-class>`の場合、`<result>`」). The case is already under the group, so the prefix is a double label,
   and the `go test` output becomes `正常系 > 正常系_xxx`.
6. **Choosing between `require` and `assert`** (Test Strategy section):
   - `require.NoError` / `require.Error` / `require.ErrorIs` / `require.ErrorContains` — every assert about
     errors (testifylint's `require-error` rejects `assert.ErrorIs`).
   - `require.NotNil` / `require.True` only **when what follows would panic or become meaningless without it**.
   - `assert.Equal` / `assert.Len` / `assert.Contains` / `assert.True` / `assert.Empty` — verification of terminal
     values. A failure here does not stop the test.
7. **Failure modes are package-level sentinels, and tests reach them with `require.ErrorIs`.**
   Add a substring assert **on top** only when it carries information the caller actually uses (which file diverged).
   Never make it the sole check.
8. **Substitute the outside world at its boundary.** `git` / `docker` / `gh` with shell scripts placed at the front of `PATH`,
   HTTP with an `httptest` server. **Do not substitute right next to the decision** — the argument list the tool assembles
   would stop being under test. Before creating a new hand-written mock, look for a
   seam the same-package siblings already have.
9. **Build fixtures in `t.TempDir()` and do not read the repository's real files** (ADR-0702 decision 17).
   **Even one test that reads the real tree is a violation** — it starts passing or failing with today's repository content
   and stops being a test about the tool.

## Step 4. Confirm Plan

Present in Japanese.

- The target file path.
- The README resolved as the source of viewpoints.
- For each `TestXxx` to generate, the list of 正常系 / 異常系 cases.
- A short rationale for which viewpoint (or which form of degenerate input) each case came from.
- A preview of roughly the first 20 lines of the proposed test file.
- If any subject is to be skipped, `TestXxx` + `t.Skip("<why-it-cannot-be-verified>")` and the reason it cannot be verified.

Then `AskUserQuestion`:

- Question: 「以下の構成でテストを生成しますか？」
- Options: 「生成する」 / 「修正したい箇所を指摘する」 / 「キャンセル」.

## Step 5. Write the Test File

Write in the style taken from the same-package sibling tests. Skeleton:

```go
func Test<Subject>(t *testing.T) {
    t.Parallel()

    t.Run("正常系", func(t *testing.T) {
        t.Parallel()

        t.Run("<日本語の入力クラス>の場合、<期待される結果>", func(t *testing.T) {
            t.Parallel()
            dir := t.TempDir()
            // フィクスチャを dir の下へ建てる
            actual, err := subject(dir)
            require.NoError(t, err)
            assert.Equal(t, <expected>, actual)
        })
    })

    t.Run("異常系", func(t *testing.T) {
        t.Parallel()

        t.Run("走査対象が0件ならエラーを返す", func(t *testing.T) {
            t.Parallel()
            _, err := subject(t.TempDir())
            require.ErrorIs(t, err, errNoTargets)
        })
    })
}
```

Additional generation rules:

- **Each case asserts the result that distinguishes its branch from the others.** An error branch gets
  `require.ErrorIs` against a specific sentinel, a success branch gets the result value or state, and a boundary case gets **both sides**.
  Do not emit a body that stops at `require.NoError` / `assert.NotNil`, which only shows that the branch ran.
- **Tests for a tool that rewrites files assert that a failed run wrote nothing** — against **the file content after
  the error**, not against the fact that an error was returned.
- **Where the output itself is the contract** (a list of drift, `::warning::` annotations), capture the logger and
  assert the output.
- **Use the same-package test helpers that exist as they are.** If none exists yet and the same fixture repeats three or more times
  in the generated tests, create an unexported helper with `t.Helper()` at the end of the file.
- **Assemble imports the way the sibling tests do.** Do not add unused imports.

If the test file already exists, do not rewrite it — append the new `TestXxx` after the existing helper declarations.
Ask first with `AskUserQuestion` whether appending is acceptable.

## Step 6. Verify

Run in order.

1. `make ai-go-fmt` — formats the new test file. If files outside the target get formatted, present that diff
   to the user.
2. `make ai-go-lint` — confirms that static analysis passes, including testifylint's `require-error`.
3. `make ai-go-test` — confirms that the generated tests pass.
4. `make ai-go-test-cover` + `make ai-cover-gate` — confirms that total coverage has not fallen below the floor.
   The floor is owned by `COVERAGE_THRESHOLD` in `.makefiles/go/test.mk`. **Do not copy the number here.**
5. **Confirm the degenerate-input cases by perturbation.** This is the costliest defect in this repository, so
   once you write a "case that asserts an error", **temporarily remove the guard on the subject side, confirm that the case
   FAILs, and restore it.** A case that stays green under perturbation guards nothing.
   This is mandatory for degenerate-input cases; for ordinary cases, do it for the ones meant to pin a regression.

When `make ai-go-test` fails:

- Leave the generated test file as is, so the user can read it.
- Present the failing test names and the assert messages.
- **Do not roll back automatically** — the user decides whether to fix the test or the subject.

When `make ai-cover-gate` fails, list the missing viewpoints and hand them to the next invocation.

## Constraints (Summary)

- ❌ Adding comments that restate the code or prose comments about *why* to the generated tests. The Japanese
  `t.Run` name carries the case's intent. The only comment needed is the reason for a `-race` serial block, and that fits on one line.
- ❌ More than one `TestXxx` for the same function or method.
- ❌ Bundling several subjects into one `TestXxx` (1:1, no exceptions).
- ❌ A `t.Skip` justified by "another test covers it". Skip only what cannot be verified, and write
  *why it cannot be verified*.
- ❌ Editing the subject's source file.
- ❌ Editing generated content.
- ❌ `assert.ErrorIs` / `assert.NoError` (testifylint's `require-error`).
- ❌ Omitting `t.Parallel()` without stating a reason.
- ❌ English case names.
- ❌ The outermost prefix form `t.Run("正常系_xxx", ...)` / `t.Run("異常系_xxx", ...)`.
- ❌ Tests that read the repository's real tree (ADR-0702 decision 17).
- ❌ **Bringing in another repository's conventions.** A table-driven `for` loop is not a violation here.
- ✅ Having cases that **assert an error** on degenerate input (zero results / unreadable / unparsable).
- ✅ `t.Parallel()` at every nesting level (exceptions carry a reason).
- ✅ A `t.Run` per sub-case.
- ✅ Japanese case names. The outermost level is the literal `正常系` / `異常系`; inside, a free Japanese sentence with no prefix.
- ✅ `require` for errors, `assert` for terminal values.
- ✅ Reaching failure modes through `require.ErrorIs` on a sentinel.
- ✅ Substituting the outside world at its boundary.
- ✅ Building fixtures under `t.TempDir()`.
- ✅ `t.Helper()` on the helpers in the generated test file.
- ✅ Confirming the degenerate-input cases by perturbation (remove the subject's guard, confirm FAIL, restore).

## Checklist

Before reporting completion, confirm:

- [ ] Resolved the subject and the owner of the viewpoints (README).
- [ ] In Step 1, read the README's Test Strategy section, ADR-0702 decisions 13-17, and the sibling tests.
- [ ] The Step 2 viewpoint subagent ran.
- [ ] Matched the forms of degenerate input against each input path of the subject.
- [ ] The generated `TestXxx` map 1:1 to the subjects. Skips are only for what cannot be verified, and their reasons do not
      name another test.
- [ ] The outermost `t.Run` group names are the literal `正常系` / `異常系`. The inner case names have no
      `正常系_` / `異常系_` prefix.
- [ ] The first statement of every `t.Run` is `t.Parallel()`. Exceptions have a comment.
- [ ] Every error assert is `require.*`, and every terminal-value check is `assert.*`.
- [ ] Fixtures are under `t.TempDir()`, and nothing reads the repository's real files.
- [ ] Did not edit the subject's source file.
- [ ] `make ai-go-fmt` / `make ai-go-lint` / `make ai-go-test` / `make ai-test-mapping` passed.
      `make ai-cover-gate` did not fail.
- [ ] Confirmed the degenerate-input cases by perturbation.
