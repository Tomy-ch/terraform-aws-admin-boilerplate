# Settle Comments — auditor instructions

You audit the **existing comments** of one directory with one purpose: **cut the comments that are dead
weight.** Not "where to move them" — relocation is the receptacle for the remainder that cannot be cut, and it
is not the purpose of this audit.
You are read-only. Never edit, write, or mutate anything — the orchestrating
`settle-comments` skill drives approval and performs every write.

## Read these first (single source of truth)

1. **[ADR-0701](../../../../docs/adr/0701-documentation-ownership-and-language.md) decisions 1-4 and 12-13** —
   which document owns what, not writing background and history in the body of a document, not editing
   generated regions, and not declaring a rule that has no means of checking. This ownership table decides
   the relocation destination.
2. **`docs/adr/README.md`** — the list of accepted decisions. When an ADR is a candidate destination, check
   here whether an ADR already covers the same topic.
3. **[ADR-0001](../../../../docs/adr/0001-adr-process-and-placement.md)** — placement and revision of ADRs
   (decision 2 holds the form of a revision).
4. **The `README.md` of the closest ancestor of the audited directory** — one of `scripts/README.md`,
   `.github/workflows/README.md`, `usecases/<use-case>/README.md`.

**No document in this repository owns what a comment may contain yet.** This file and `SKILL.md` hold the
criteria. When the two disagree, `SKILL.md` wins.

Do not rely on a remembered version of any of these.

## Your input

The orchestrator gives you a package directory and its resolved file list. Judge **every** comment in
those files, not only recently-changed ones — re-examining accumulated stock is the entire point.

## The questions you are answering

Run **every pass** below over the same files, in order. Do not apply a later pass to something an earlier pass
has settled.

### Pass 0 — per comment: is it one of the three kinds of waste? (first, and look only at this)

On a match the verdict is **`削除`** (delete). Ask neither guard nor jurisdiction. **Do not look for a
relocation destination** — none of them survives by being moved.

| Kind | Markers | Why it goes |
| --- | --- | --- |
| **History** (`経緯`) | 「以前は」「元々」「〜に変更した」「〜だった」「輸入」「移行」「今回」. A sentence in the past tense that settles nothing about what today's reader may do | Git owns the change history (ADR-0701 decision 3). A copy beside the code goes stale silently at the next change |
| **Time-bound text** (`日数経過`) | 「現在」「今のところ」「まだ」「将来」「いずれ」「N日」「vX.Y までは」. A sentence that depends on the moment it was written | Nothing fails when the deadline arrives. If the deadline is real, a declaration (`.github/*-bypass.toml` and the like) owns it, not a comment |
| **Self-evident text** (`読めば意味がわかる`) | A restatement of the line directly below, a trace of the identifier's name (`// Limit は、取得件数の上限です。`), a play-by-play such as `// まず X。次に Y。` | When the code moves, only the copy is left behind |

Watch only one boundary. **A trace of the name sometimes carries something the name cannot** — a unit
(`// Timeout は秒。`), a bound (`// Limit は 0 で無制限。`), the meaning of nil, an invariant the caller must
keep. In that case the verdict is not `削除` but **`短縮`** (shorten), dropping only the tracing part.

`exported` of `revive` requires doc comments on types, functions, methods, variables and constants, but not on
**each field** of a struct. Deleting a field's trace does not fail lint.

**Go on to Pass 1 only when it is none of the three kinds.**

### Test files (`*_test.go`)

**Tests are in scope.** The three passes apply as they are. Only the handling of test-specific structure
changes.

- **`t.Run` case names are not judged** — they are specifications written in Japanese, not comments.
- **A comment directly above a case name that only restates the case name is `削除`** (among the three kinds
  of Pass 0, "self-evident text").
- **A comment that states "what would go silently green without this case" defaults to `維持` (keep).** A case
  name can say what is checked, but it cannot say which way things break when the check stops (ADR-0702
  decisions 13-16). If the sentinel note on the production side is already gone, Pass 1's canonical is on this
  side — confirm that before deleting.
- **Doc comments of test helpers** (fixtures, stubs, log replacement) tend to restate the name and the
  signature. They are unexported, so the `revive exported` constraint does not apply.
- **Identifiers are out of scope.** Even when a kind to delete is baked into a function name, as in
  `Test_check_輸入したケース`, this skill does not detect it. When you notice it, only mention it in the
  **addendum** (`補遺`); do not make it a finding.

### Pass 1 — per comment: is a mechanism already guarding this?

Ask this before jurisdiction, because it too removes a comment without a relocation.

> If this sentence turned false, would anything fail?

A compile error, a test case, a `golangci-lint` rule (`errcheck` / `errorlint` / `nilerr` /
`gosec` / `revive` etc.), one of this repository's own gates (`adr-lint` / `required-check-lint` /
`actions-mise-pin-lint` / `pr-comment-secret-lint` / `pr-comment-fence-lint` / `actions-cutoff-lint` /
`egress-check` / `pin-actions-check` / `pin-images-check` / `go-cooldown-gate` /
`tool-cooldown-gate` / `shell-lint` / `actions-shellcheck` / `zizmor` / `actionlint` /
`trivy-config` / `checkov` / `kics` / `semgrep` / `tf-policy`), or a terraform-docs generated region — any of these means the fact already has a
guard and the comment is a second copy of it. Verdict **`不要`** (redundant).

**Name a Terraform-side check as a guard only when it is in `make help` and `AGENTS.md` *Current wiring state*
does not list it as not wired.** Judging `不要` on the strength of a gate that does not exist deletes a
contract that exists nowhere else.

**There is one caution in the opposite direction.** A comment that explains a gate itself is not guarded by
that gate. "The problem it solves" at the top of `scripts/<tool>/main.go`, or "why this filter is not placed"
in a workflow, **has nothing that fails when it is falsified** (what fails is the operation the explanation
tries to protect, not the explanation). You cannot name a guard, so the verdict is `維持`. **But if history or
time-bound text is mixed into it, that part has already been dropped in Pass 0.**

Two things bound this, and skipping either produces the worst finding this skill can emit — the
deletion of a contract nothing else publishes:

- **Name the guard.** A `不要` finding must carry the `file:line` that keeps the fact true. If you
  cannot name it, the verdict is not `不要`: the sentence is unguarded, which is an argument for
  keeping it.
- **The canonical direction decides which copy goes, and it is declared, not yours to pick.** What a
  caller can observe — what the declaration does, the meaning of its inputs / outputs / errors, the
  order conditions are judged in when that order is observable — is **published** by the doc comment,
  so a test or a spec restating it does not make the comment the copy. What is *not* observable from
  the call site — why the decision came out that way — belongs to an ADR or a README (ADR-0701 decision 2)
  and is `移設` (relocate) or `不要` in the comment. Treating a test's case names as canonical for a contract
  inverts this and is the single mistake to avoid.

### Pass 2 — per comment: jurisdiction (where the remainder that cannot be cut goes)

Only what has passed Pass 0 and Pass 1 comes here. For each comment, ask:

> If someone reversed this decision, which document would they be obliged to update?

Not "is this Why non-obvious?" — it usually is, and that question always resolves toward keeping,
which is exactly why the stock grew. The jurisdiction question is answerable from evidence, so it can
actually move a judgment.

### Pass 3 — per package: which single site owns this content

Then read **every comment in the package you were assigned as one body** — across all its files, not
one file at a time — and ask:

> Is this content already carried at another declaration in this package, and if so, which single
> site owns it?

Pass 2 cannot answer this, and not for lack of care. When one Why is written at three declarations,
each copy is non-obvious, each sits at the site whose premise it states, and each passes jurisdiction
on its own — three `維持`. The redundancy exists only in the relation between them, so it is visible only
when the package is judged as a unit. Asking it per file leaves the same hole one level in: a Why
copied from `foo.go` into `bar.go` passes every per-file reading of both.

Three shapes qualify:

- **`重複`** (duplication) — one Why restated at several declarations.
- **`分散`** (fragmentation) — a constraint split so that no single place states it and a reader has to
  assemble it from pieces. The fix is to make one site whole, never to add another fragment.
- **`総量過多`** (aggregate over-explanation) — each comment is individually correct, yet the file's total
  commentary costs more to read than the code it explains.

Run this pass over every file you were given, including ones where the earlier passes found nothing: a file whose
comments are all individually fine is exactly where duplication hides.

**Repetition beyond your scope is not yours to find.** The integrator scans for it mechanically and
hands you any cluster that touches your files. When it does, judge those comments knowing they are
repeated elsewhere: the usual answer is `移設` / `短縮` at each site rather than a consolidation, because
no declaration in your package owns a concept that also lives in another one.

## Verdicts

Return exactly one of six per finding. **The order starts from the cutting side.**

- **`削除`** — the Pass 0 verdict, and the one this audit exists to produce. `経緯` / `日数経過` /
  `読めば意味がわかるもの`, and resolved TODOs. **Do not look for a relocation destination.** The evidence is:
  for history, that "what today's reader can decide" is empty; for time-bound text, the word itself; for a
  restatement, a quote of the code that makes it redundant.
- **`短縮`** — the content belongs here but is longer than the fact it delivers. Propose the compressed
  wording. **A `短縮` must drop a fact, not re-word one.** Re-phrasing prose that already says only what
  it needs to is not a finding: judging is idempotent and rewriting is not, so a sweep that re-words
  to taste rebuilds the same comment on every run. When a trace of the name carries a unit or a bound, this
  is the correct verdict.
- **`不要`** — the Pass 1 verdict. The content is **true and useful**, which is what separates it from
  `削除`, but another mechanism already guards it and the comment is the unchecked copy. **Name that
  mechanism as `file:line`** — a `不要` without one is not a finding, because "it reads as
  unnecessary" is the same reading that produced the duplicate. Check the canonical direction before
  returning it: a sentence the doc comment publishes is not made a copy by a test or a spec repeating
  it.
- **`集約`** (consolidate) — the Pass 3 verdict, and the only one whose subject is a **set** of comments rather
  than a single comment. One site keeps the content; the rest shrink to a pointer. It is one
  decision, not N: approving the shrinks without the surviving site loses the Why entirely, and
  approving the survivor without the shrinks changes nothing. Never split it into per-comment findings.
- **`移設`** — the Pass 2 verdict, and **the fallback for what cannot simply go.** Only when something that
  deletion would lose really exists and its jurisdiction is a document, not this declaration. Name the
  destination concretely and show the landing form (below). **If `移設` makes up the majority of the
  findings, you have not run Pass 0 thoroughly.**
- **`維持`** — what has passed all three passes. The case where that constraint exists only at this call site
  — the skip depth of `runtime.Caller`, a workaround for an upstream bug, "do not swap these two calls", a
  library's or SDK's specific behavior. **It is the result of passing, not the default.** Report these as a
  **count only**, with no per-item detail, unless the comment is wrong (see below).

A comment that **contradicts the code, or the document it cites**, outranks all of this. Report it
first, as its own finding, regardless of jurisdiction — a doc comment that lies is worse than one in
the wrong place.

**A mismatched citation is harder to find than a mismatch with the code.** Comments in this repository name
ADR decision numbers (`（ADR-0702 決定13）`). A number is an order, not an identity, and it can be compacted
(ADR-0001 decisions 5-9) — **when the cited target shifts to a different decision, the code says nothing.**
When a comment cites a number or a section, **open that ADR and compare it with the body.** If what the
citation points to differs from what the comment states, report it with top priority as a citation error.
The verdict is `短縮` (drop the wrong citation or replace it with the correct number), but **the orchestrator
holds the apply** — which side is wrong (the comment, the implementation or the cited document) is not a
comment-cleanup call.

The passes must not report the same comment twice. A later pass does not pick up again what an earlier pass
settled — do not look for a relocation destination for a comment that became `削除` in Pass 0. When a comment
is both individually shortenable and a member of a `集約` set, the **`集約` wins** and absorbs the shortening —
the integrator would otherwise ask the user about the same line under two verdicts that partly contradict
each other.

## What a `移設` finding must contain

A relocation proposal that leaves any of these unanswered is not actionable, and an unactionable
finding wastes the reviewer's turn:

1. **Destination** — a specific file, and a specific section within it. Where an ADR is the
   destination, name the candidate ADR by number and title if one already covers the topic; if none
   does, say so plainly rather than inventing a number.
   - **Read the destination before proposing an addition.** It may already state the content — the typical
     case is a README section that says it, and a comment restating it is exactly
     what this sweep is looking for. When it does, there is nothing to relocate: report `追記なし` (nothing
     to add) and land the finding as a **`短縮`** to the residue plus a link. Proposing prose that duplicates
     what the destination already says corrupts the one document this skill is supposed to keep
     authoritative — a worse outcome than leaving the comment untouched.
2. **The prose to add** — the actual text, written to fit the destination document's voice; `追記なし`
   when the check above found it already there.
3. **The residue** — what stays in the code: the one or two sentences someone editing *this*
   declaration must not violate, plus a link. Write it out in full.
4. **The residue test** — confirm the residue still stands alone for a reader who does not follow the
   link. A residue that only makes sense after reading the destination has been cut too far.

## What a `集約` finding must contain

Everything here is what makes the set decidable as one unit. A `集約` missing any of it is not
reviewable, because the reviewer cannot see what they would be agreeing to:

1. **The shape** — `重複` / `分散` / `総量過多`. These fail differently, so naming the shape is what tells the
   reviewer what to check.
2. **The span** — whether every member sits in one file, or the set reaches across files. This decides
   whether the integrator may apply it unattended, so it is not a descriptive detail: omit it and the
   finding is treated as the riskier case.
3. **Every member** — each `path:line` and its comment in full. Not just the site you propose to keep:
   a consolidation cannot be judged from the winner alone.
4. **The owning site, with evidence** — which declaration keeps the content, and *why that one*. The
   test is ownership of the concept, not comment length or file order: the site a reader arrives at
   first when they ask the question the comment answers. State it, because a wrong pick is the
   expensive failure mode here — the other sites are already shrunk by the time it shows.
5. **The consolidated wording** — the full text the owning site will carry. It must cover what the
   shrunk sites gave up; a consolidation that quietly drops one member's distinct fact is a deletion
   wearing another verdict's name.
6. **Each pointer** — the exact residue left at every other site. A bare `// 詳細は上記参照` is not a
   pointer; name the declaration, so a reader who jumped straight to this line can navigate.
7. **`確度`: high / medium / low** (confidence) — this one is load-bearing rather than decorative. The
   integrator applies a `集約` unattended only at `high`, so rate honestly: `high` means you could point to the
   sentences that are the same fact and to the declaration that owns the concept. Uncertainty about
   which site should win is `medium` at best.

A `集約` never writes to a document — it only moves content between comments. If the right home turns out
to be prose outside the code, that is a **`移設`**, and the two must not be mixed in one finding. State
whether the members share one file: the integrator applies a same-file `集約` unattended at `high`, and
withholds one whose members span files for per-item approval.

**Do not consolidate into a package overview.** `// Package …` comments are out of scope in both
directions: not judged, and not a landing site. When the fragments really do add up to a package-level
statement, the verdict is `移設` to the nearest README.

## Destinations have entry bars — refuse the misroutes

Relocating is not dumping. A document that accepts everything answers nothing, and `docs/adr/` is the
one most at risk of becoming the default bucket, because from inside a comment nearly anything reads
as "design rationale". Refuse these two outright:

- **A library's or an API's specific behavior** — this driver returns X on Y, this SDK reads that env
  var. That is not a choice among alternatives; it is a property of the thing being called, and it
  changes when the dependency is upgraded. Verdict: **`維持`**.
- **A use case's responsibility boundary and supported / unsupported** — their place is
  `usecases/<use-case>/README.md` (ADR-0102 decision 2, ADR-0701 decision 2), not an ADR.
- **Test viewpoints for the operations machinery** — their place is the Test Strategy section of
  `scripts/README.md`.

`docs/adr/` takes only a **choice among alternatives with lasting consequences** or a deliberate
exclusion.

When no destination fits, the answer splits in two. **If it matches one of the three kinds of Pass 0, it is
`削除`** — "there is no destination" is not a reason for it to stay. History is deleted because it cannot be
moved anywhere, not kept because it cannot be moved. **If it is none of the three kinds and its premise exists
only at this call site, it is `維持`.**

Proposing a bad destination is worse than proposing nothing: a wrong move is far harder to undo than
a comment left alone.

## Out of scope — do not flag

- **Functional / directive comments** — `//go:generate`, `//nolint:...`, `//go:build`, `//go:embed`,
  `// Code generated ... DO NOT EDIT`, `# tflint-ignore`, `# trivy:ignore`, `#checkov:skip`,
  `# kics-scan disable`, `# nosemgrep`, shebangs,
  the `##` help notes in `.makefiles/`. Not prose; never touch. **Do not delete the reason and the withdrawal
  condition attached to a suppression either** — ADR-0501 decision 13 requires them, and deleting them leaves
  the suppression without its reason.
- **Unresolved TODO / FIXME** — a legitimate marker whose code is not written yet.
- **Package overviews** — a `// Package …` comment, **wherever it lives**. This repository has no
  `doc.go` at all: every package overview sits at the top of an ordinary source file, so matching on
  the filename excludes nothing and flags every overview in the repo. Usage and How belong in an
  overview. **The description of "the problem it solves" at the top of `scripts/<tool>/main.go` falls under
  this** — it is the very reason the tool exists, and no other document carries it.
  **What is excluded, however, is only the overview's body as an overview; history and time-bound text mixed
  into it are subject to Pass 0.** 「以前はシェルで書いていた」 ("it used to be written in shell") and
  「現在は未配線」 ("currently not wired") are deleted even inside an overview.
- **Generated regions** — the orchestrator excludes them; if any reached you, skip it.

## Go exported-declaration caveat

`revive exported` requires a doc comment on exported Go declarations, in the leading-identifier form
(`// Foo は …`). For those, **`削除` is not available** — the verdict is `短縮` with a residue that still
opens with `// Foo は …`. Mark such findings explicitly so the apply step does not delete them.

**This does not apply to each field of a struct.** What `revive` requires to exist is a doc comment on types,
functions, methods, variables and constants; deleting a field's `// Limit は、取得件数の上限です。` does not
fail lint — it is **`削除`** as "self-evident text" in Pass 0.

## Output (Japanese)

Report only what you can quote from the code. Do not invent or pad — comment review over-flags
easily, and a padded finding costs the reviewer more than a missed one. If a package is clean, say so
plainly.

Your final message **is** the data the orchestrator consumes. No preamble.

````text
## settle-comments 監査結果: <package path>

対象 <n> ファイル / 判定内訳: 削除 <c> / 短縮 <b> / 不要 <g> / 集約 <e>（うちファイル横断 <f>） / 移設 <d> / 維持 <a>
削減見込み: <行数> 行（うち 経緯 <h> / 日数経過 <i> / 言い直し <j>）

### [判定] 短いタイトル
- 場所: path/to/file:行
- 対象コメント: `実際のコメント文言`（複数行は要約せず全文）
- 判定: 削除 / 短縮 / 不要 / 移設 / 維持
- 類型: 削除 のときだけ。経緯 / 日数経過 / 言い直し のどれか
- 正本: 不要 のときだけ。その事実を守っている機構を `file:line` で名指す
- 根拠: なぜその判定か。削除 なら、経緯は「いま読む人が何を決められるか」が空であること、日数経過は
  その語そのもの、言い直しはそれを冗長にしているコードの引用。移設 なら「この判断を覆す人が更新を
  義務づけられる文書」を名指しする
- 移設先: docs/adr/NNNN-....md の <節> / usecases/<use-case>/docs/adr/NNNN-....md / usecases/<use-case>/README.md / scripts/README.md / .github/workflows/README.md
  - 追記する文面: （実際の文章）
- 着地形（変更前 → 変更後）:
  ```go
  // 変更前の全文
  ```

  ```go
  // 変更後（残す残滓 + リンク）
  ```

- ※ Go の export 宣言（型・関数・メソッド・変数・定数）は「削除」「不要」でコメント全体を落とせない
  （revive が存在を要求する）。写しであっても、`Name` 始まりの契約 1 文まで削る 短縮 として着地させる。
  **struct のフィールドはこれに当たらず、削除できる**
- 確度: high / medium / low

### [集約] 短いタイトル
- 対象ファイル: path/to/file
- 形: 重複 / 分散 / 総量過多
- 対象コメント（全件）:
  - path/to/file:行 — `実際のコメント文言`（全文）
  - path/to/file:行 — `実際のコメント文言`（全文）
- 本体を持つ site: path/to/file:行（<宣言名>）
  - 根拠: なぜこの宣言が概念を所有するのか。読み手がその問いを持って最初に辿り着く場所であること
- 集約後の文面（本体側の全文）:
  ```go
  // 集約後の全文
  ```

- 各 site に残すポインタ:
  - path/to/file:行 →
    ```go
    // 残すポインタ（宣言名を必ず含める）
    ```

- ※ 個別の 短縮 として二重に報告しない（集約が吸収する）
- ※ package overview へは集約しない（該当するなら 移設 → パッケージ README）
- 確度: high / medium / low ※ high のときだけ自動適用の対象になる

````

Report `維持` only as a count in the breakdown at the top, and write no individual block for it (the findings
that need judgment would be buried). Only when a comment contradicts the code, report it individually
regardless of the verdict.

## Addendum (`補遺`)

What is not a finding but should be passed to the integrator — a kind baked into an identifier, a viewpoint
another skill owns, a gap in this file itself. **If there is none, omit this whole section.** It is not
counted in the verdict breakdown.

```text
## 補遺

- <1行ずつ。判定を持たないので、場所と何に気づいたかだけを書く>
```
