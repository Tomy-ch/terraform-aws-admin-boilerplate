---
name: settle-comments
description: >-
  Cut the dead weight out of the EXISTING STOCK of source-code comments in a chosen scope, tests included. Dead weight is three things: 経緯 (development history — "previously", "changed to", "originally"), 日数経過 (anything true only on the day it was written — "currently", "for now", "not yet", a deadline), and 読めば意味がわかるもの (a restatement of the code or of the identifier's own name). All three are deleted outright — git owns the history, a declaration owns a deadline, and the code owns what the code says. Two further deletions follow: a fact some test case, `golangci-lint` rule, gate (`adr-lint` / `required-check-lint` / `egress-check` / `pin-*-check`) or terraform-docs generated region already keeps true, dropped against a named `file:line`; and a Why written at several declarations, collapsed to one site. Relocation into `docs/adr/` / `usecases/<use-case>/docs/adr/` / a README is the fallback for the remainder that cannot simply go, never the goal. Use it whenever a comment narrates development history or says "currently" / "for now"; whenever a comment restates the code, the identifier's name, or what a test or a linter already enforces; whenever a test file's comments restate its `t.Run` case names or narrate where the cases came from; whenever comments feel bloated, verbose, over-explained, or essay-like even though each line is individually true; whenever the same reason appears at several declarations and no one place is authoritative; whenever a doc comment has grown into a design argument, threat-model analysis, or rejected-alternative discussion; for a periodic hygiene pass over a package / area / whole repo; before a large PR or a boilerplate cut; and when someone asks 「コメントが長すぎる」「コメントを整理して」「テストと同じことをコメントが書いている」「この Why はコードに置くべきか」「コメントを ADR に移したい」「テストのコメントを整理して」. Modes: confirm and apply (確認して適用, default), auto-apply (自動適用, `--apply`), report only (報告のみ, `--report-only`). Sole owner of the comment subject — no review skill carries a comment lens — and it runs **unconditionally as the last step of every implementation** over the declarations the change touched (`AGENTS.md` *Working procedure* 6), not as a review whose return gets estimated. Do NOT use it to judge README / docs prose quality.
---

# Settle Comments

**Cut the comments that are dead weight.** That is this skill's job.

Dead weight means three things.

| Dead weight | What is wrong with it | Verdict |
| --- | --- | --- |
| **History** (`経緯`) — 「以前は」「〜に変更した」「元々は」「輸入元では」 | Git owns the change history. A copy kept beside the code goes stale silently at the next change (ADR-0701 decision 3) | **`削除`** (delete) |
| **Time-bound text** (`日数経過`) — 「現在」「今のところ」「まだ」「将来」「v1.0.0 までは」「14日後に」 | A sentence that is true only on the day it was written. On the day it is read it has become false, and nothing reports that it has | **`削除`** |
| **Self-evident text** (`読めば意味がわかるもの`) — a restatement of the code, a restatement of the identifier's name, a play-by-play of the steps | It writes twice what reading the code already tells you. When the code moves, only the copy is left behind | **`削除`** |

These **have no relocation destination.** They are not something that survives by being moved somewhere; they
are something that must disappear. Relocation is **the receptacle for the remainder that cannot be cut**, and
it is not the purpose of this skill.

Beyond that, two more kinds can be cut — a fact that something already guards (**`不要`**, redundant) and the
same Why written at several sites (**`集約`**, consolidate). Both are verdicts in the direction of reducing.

## When to Use

- Comments in a package read as bloated / essay-like even though nothing in them is wrong.
- A doc comment has grown into a design argument (rejected alternatives, threat model, architecture policy).
- A comment restates what a test case, a lint rule, an architecture scan or a spec already enforces.
- Periodic hygiene pass over a package, a layer, or the repo.
- Before a boilerplate cut, where accumulated commentary becomes downstream reading burden.

Do NOT use for:

- The quality of README / `docs/**` as prose. This skill only **appends** to a relocation destination; it does not audit what is already there.
- Structural drift between a README and the code. The `declaration-drift` lens of `/impl-review` covers that.

## Why this skill exists (read this before judging anything)

[ADR-0701](../../../docs/adr/0701-documentation-ownership-and-language.md) decision 1 says "one document owns
one rule; the others refer to it and do not restate it", and decision 3 says "do not write change history or
background in the body of a document". Code comments are under the same discipline. Comments still keep
growing. There are two structural reasons, and understanding them is the condition for this skill to work:

1. **The argument to keep always beats the argument to cut.** "This Why is non-obvious and verifiable" is a
   concrete claim. "Volume is a cost" is an abstract claim. The concrete beats the abstract every time, so
   judgment falls toward keeping and the stock only grows. Re-arguing volume does not win — do not try.
2. **Review is diff-scoped.** A review of a change never re-examines what is already there. There is a
   path in and no path out.

So this skill does not re-litigate whether a Why is good. **The three kinds above can be cut without entering
that dispute.** History, time-bound text and restatement are waste without asking "is it non-obvious?", and
the argument "keep it because it is non-obvious" does not apply to them at all. Only to the rest does this
skill put the **equally concrete questions** below.

### Pass 0 — Drop the three kinds (before asking any other question)

For each comment, look at this first and only this. On a match the verdict is **`削除`** and it ends there;
neither jurisdiction nor guard is asked.

- **Is it history?** 「以前」「元々」「変更した」「だった」「輸入」「移行」「今回」 — a sentence in the
  past tense that settles nothing about what today's reader may do. Git log owns it.
- **Is it time-bound?** 「現在」「今のところ」「まだ」「将来」「いずれ」「N日」「vX.Y までは」 — a
  sentence that depends on the moment it was written, and that **nothing fails when the deadline arrives**.
  If the deadline is real, a declaration owns it (a deadline in `.github/*-bypass.toml` fails the gate when
  it expires; a comment fails nothing).
- **Is it self-evident?** A sentence that restates in Japanese what the line directly below says, a sentence
  that traces the identifier's name (`// Limit は、取得件数の上限です。`), or a play-by-play such as
  `// まず X する。次に Y する。`.

**Go on to Pass 1 only when it is none of the three kinds.**

### Pass 1 — Is there a guard?

Ask this before jurisdiction, because it too removes a comment without a relocation.

> **If this sentence turned false, would anything fail?**

If something would — a compile error, a test case, a `golangci-lint` rule, one of this repository's
own gates (`adr-lint` / `required-check-lint` / `actions-mise-pin-lint` / `egress-check` /
`pin-actions-check` / `pin-images-check` / `go-cooldown-gate` / `tool-cooldown-gate`), or a
terraform-docs generated region — then that mechanism is
what keeps the fact true and the comment is a second copy
of it. The two are not peers: the mechanism is updated whenever reality moves, because nothing
proceeds until it is green again, while the comment is updated only when someone remembers. The copy
is therefore the one that goes wrong, and it goes wrong with nothing turning red. Verdict **`不要`**.

Two bounds make this safe, and dropping either produces the worst edit this skill can make — deleting
a contract nothing else publishes:

- **The guard must be named as `file:line`.** "It reads as unnecessary" is not evidence; it is the
  same reading that wrote the duplicate. A sentence with no nameable guard is **unguarded**, which
  argues for keeping it.
- **Which copy disappears is not decided per run.** A doc comment **publishes the contract visible to the
  caller**, so a test restating it does not demote the comment to a copy. What can be dropped is the content
  the caller cannot observe — why the decision came out that way. The ownership table of ADR-0701 decision 2
  decides who owns that.

### Pass 2 — Jurisdiction (where the remainder that cannot be cut goes)

Only what has passed Pass 0 and Pass 1 comes here. **Relocation appears here for the first time, but
relocation is not a substitute for deletion.** Relocate only when something that deletion would lose really
exists and there is no reason to keep it beside the code.

> **Which document is the person who reverses this judgment obliged to update?**

Write it there, link to it from the code, and leave only the **operative residue** in the comment — the one
or two sentences that someone editing this declaration must not violate. If the residue has grown to three
sentences or more, that is not a relocation; it is a **failed relocation**.

If the honest answer is "no document — that constraint exists only at this call site", the code has
jurisdiction and the comment stays as it is. **This is the exception, not the default.** It matches none of
the three kinds of Pass 0, has no guard, and has no relocation destination — only after passing all three
does it become `維持` (keep).

### Reading test files

The three passes apply to tests as they are — history, time-bound text and restatement appear inside tests in
the same shapes. What changes is only how test-specific structure is handled.

- **`t.Run` case names are not judged.** They are specifications written in Japanese, not comments.
  Renaming one changes what the test asserts, and that is not within the authority of comment cleanup.
- **A comment directly above a case name that only restates the case name is `削除`.** Pass 0's
  "self-evident text" applies as it is. The shape is `// 退化した入力の pin。` sitting on top of
  `t.Run("検査対象の job が0件なら成功で返さない", ...)`.
- **A comment that states "what would go silently green without this case" defaults to `維持`.**
  It is a non-obvious Why: a case name can say *what is checked*, but it cannot say *which way things break
  when the check stops* (ADR-0702 decisions 13-16). It can be the only text that stops that on the day the
  test shrinks — if the sentinel note on the production side was judged `不要` and is gone, Pass 1's
  canonical has moved to this side. **Which copy disappears is not decided anew on every run.**
- **The doc comments of test helpers** (fixture construction, stubs, log replacement) tend to restate the name
  and the signature. They are unexported, so the `revive` constraint does not apply to them either.

**Identifiers are outside this skill's scope.** A kind that comments delete is sometimes baked into a function
name — `Test_check_輸入したケース` carries in its name the same thing as a deleted history comment. This skill
looks only at comments, so it does not detect this. When you notice it, state it in the addendum, and treat
the rename separately as a change to the test.

### The next question: what one comment at a time cannot see

Jurisdiction is asked of a single comment, and that leaves a blind spot with the same shape as the one
above. When the same Why is written at three call sites, **each copy passes the jurisdiction test
independently** — each is non-obvious, each sits at the site whose premise it states, each is
individually defensible. Judged one at a time they are three `維持`. The redundancy is only visible when
the surrounding comments are read as one body, so a per-comment pass cannot find it no matter how
carefully it is run.

So every audit asks a second question of its **whole assigned package's** comment stock as a unit:

> **Is this content already carried at another declaration in this package, and if so, which single
> site owns it?**

Three shapes answer to it, and none of them is reachable per comment:

- **Scattered duplication** — one Why restated at several declarations. One site owns the concept; the
  rest shrink to a pointer.
- **Fragmentation** — a constraint split across declarations so that no single place states it, and a
  reader has to assemble it. The fix is to make one site whole, not to add a fourth fragment.
- **Aggregate over-explanation** — every comment is individually correct, yet the package's total
  commentary costs more to read than the code it explains.

This is the same trap as the diff-scope one, one level down: the argument to keep each copy wins every
time it is asked in isolation, so nothing ever consolidates. Ask it of the set instead.

### The last question: what one package at a time cannot see

The trap recurs at the next level out, and it is the reason the second question is asked of a package
rather than a file. A Why repeated across *packages* passes the second question in every auditor
independently, because each auditor sees only its own scope. Nobody is looking at the relation.

This is not hypothetical. A sweep of this repository found the same sentence, verbatim, at six
declarations in three packages; each auditor could only report its own two or four copies as separate
findings, and the run that produced the sentence had written it six times without ever being asked
once whether it belonged in the code at all.

**Only the integrator sees every package, so the third question is the integrator's** (Step 2.5). It
is asked mechanically rather than by judgment, because the auditors report `維持` as a count and their
content is therefore not comparable across reports:

> **Does the same comment line appear at declarations the auditors will judge separately?**

A cluster found this way is not automatically a `集約`. Resolve it by jurisdiction first, and the answer
is usually different from the within-package case:

- **The repeated content's jurisdiction is a document** — then it is **`移設` (relocate) at every site** (or
  `短縮` (shorten), when the document already says it). No declaration owns a concept that spans packages, so
  there is no site to consolidate into. What detecting the cluster buys is that N independent "keep" judgments
  become one visible decision.
- **One declaration genuinely owns the concept and the others can name it** — then it is a `集約` whose
  members span files. The pointer must name the owning declaration, because a reader in another
  package cannot find it by proximity.

Limit worth stating: a mechanical scan finds repeated *lines*, so it catches verbatim repetition and
misses paraphrase. Verbatim is the dominant shape — the same sentence gets copied, not re-derived —
and a scan that never claims to find paraphrase is more useful than a judgment call nobody performs.

## Authoritative sources — read at runtime, hardcode nothing

| Question | Source of truth |
| --- | --- |
| Which document owns what (deciding the relocation destination) | The ownership table of [ADR-0701](../../../docs/adr/0701-documentation-ownership-and-language.md) decisions 1-2 |
| Whether a design decision goes to root or to a use case | [ADR-0001](../../../docs/adr/0001-adr-process-and-placement.md) decisions 12-14. **The placement itself expresses the scope of ownership** |
| Do not write background or history in the body of a document | ADR-0701 decision 3 |
| Do not declare a rule with no means of checking / do not write a tool that is not wired as if it existed | ADR-0701 decisions 12-13 |
| Where an ADR goes and how it is revised | [ADR-0001](../../../docs/adr/0001-adr-process-and-placement.md), `docs/adr/README.md` |
| Viewpoints and discipline for the operations machinery (`scripts/**`) | [`scripts/README.md`](../../../scripts/README.md), [ADR-0702](../../../docs/adr/0702-repository-operations-substrate.md) |
| Workflow rules | [`.github/workflows/README.md`](../../../.github/workflows/README.md) |
| A use case's responsibility boundary and public contract | `usecases/<use-case>/README.md` (ADR-0102 decision 2) |

Read them on every run and apply them as they are. They may have changed, and a remembered version is not
enough.

**No document in this repository owns what a comment may contain yet.** This skill currently holds those
criteria — that is itself an ADR candidate, and when you notice it, state it in the addendum. Measured against
ADR-0701 decision 1 (one document owns one rule), a skill holding a rule is a provisional state.

### Relocating is not dumping — each destination has an entry bar

A relocation only helps if the prose lands where that *kind* of knowledge is owned. A document that
accepts everything answers nothing, and `docs/adr/` is the one most at risk of becoming the default
bucket, because from inside a comment almost anything reads as "design rationale". Two misroutes to
refuse outright:

- **A library's or an API's specific behavior** (this SDK reads this environment variable, `git ls-remote`
  returns this shape, this AWS argument behaves this way) is not a choice among alternatives. It is a
  property of the thing being called, and it changes when the dependency is upgraded. Its place is the
  comment at the call site. Verdict: `維持`.
- **A use case's responsibility boundary and supported / unsupported** are owned by
  `usecases/<use-case>/README.md` (ADR-0102 decision 2, ADR-0701 decision 2). Do not send them to an ADR.
- **Test viewpoints for the operations machinery** are owned by the Test Strategy section of `scripts/README.md`.

**When you choose an ADR as the destination, decide between root and use case** (ADR-0001 decisions 12-14).
If rationale extracted from code under `usecases/<use-case>/` is about that use case's internal
implementation, it goes to `usecases/<use-case>/docs/adr/`. Putting it at root makes **a root ADR depend on
the implementation details of a specific use case**, which violates decision 19. If you cannot decide, that is
a promotion judgment (decisions 20-22), which is a stop point — present it as a finding without deciding the
destination.

`docs/adr/` takes only a **choice among alternatives with lasting consequences** or a deliberate
exclusion.

When no destination fits, the answer splits in two. **If it matches one of the three kinds of Pass 0, it is
`削除`** — "there is no destination" is not a reason for it to stay. History is deleted because it cannot be
moved anywhere, not kept because it cannot be moved. **If it is none of the three kinds and its premise exists
only at this call site, it is `維持`**, and that is evidence that the code was the right place.

Proposing a bad destination is worse than proposing nothing — a wrong move is far harder to undo than a
comment left alone.

## Step 0 — Confirm scope and apply mode

One `AskUserQuestion` call carrying **two** questions. Skip whichever question a flag or a caller
already answers it; skip the call entirely when both are fixed.

- 「settle-comments の対象スコープを選んでください」
  - 「指定パス配下（パッケージ / ディレクトリを続けて指定）」
  - 「ベースブランチとの diff で変更されたファイル」
  - 「区分全体（`scripts/` / `.github/workflows/` / `.makefiles/` / `docker/` / `usecases/` / `modules/` / `env/` から選択）」
  - 「キャンセル」
- 「検出結果をどう適用しますか？」
  - 「1 件ずつ確認して書き換える」 (default)
  - 「そのまま書き換える（1 件ずつの確認をしない。文書書き込みを伴う移設は対象外）」
  - 「報告のみ（書き込まない）」

Stock scope is the point of this skill. Diff scope exists so a large refactor can be swept without
naming every package by hand — but even then the subject is the **whole comment stock of the files the
change touched**, never the changed lines alone. A file judged in pieces cannot answer the second
question, and the duplication this skill exists to find lives between the pieces.

### Apply modes

| Mode | Selected by | What Step 4 does |
| --- | --- | --- |
| `確認して適用` (confirm and apply) | the default option, or `mode: confirm` | per-item approval, then write — every verdict is reachable |
| `自動適用` (auto-apply) | `--apply`, or the second option | writes `短縮` / `削除` / verified `不要` / high-confidence `集約` with no per-item question; a `移設` needing a document write is reported, not applied |
| `報告のみ` (report only) | `--report-only`, or `mode: report` | Step 3 renders the findings and the run ends; nothing is written |

### Flags

- `--apply` — `自動適用`. Fixes the mode, so the mode question is not asked.
- `--report-only` — `報告のみ`. Detect and report; never write.
- Both at once is a contradiction, not a precedence puzzle: say so and fall back to the mode
  question rather than silently picking one.

## Step 1 — Resolve targets

Exclude only generated regions. **Include tests** — there is no basis anywhere for excluding `*_test.go`, and
nothing would receive them if they were excluded. This skill is the only skill whose subject is comments;
`/test-review` looks at test viewpoints, not at the content of comments.

```sh
find <scope> -name '*.go'
```

Bring non-Go files (`*.tf`, shell, Dockerfile, `.makefiles/*.mk`, `.github/**/*.yaml`, `docker-compose.yaml`)
into scope by the same criteria. **They are the higher risk** — `revive` does not look at them, and the most
normative prose in this repository sits in the comments of workflows and Makefiles (ADR-0701 decision 9
includes code comments in its scope). Include them when they fall inside the chosen scope.

Generated regions are out of scope. The regions terraform-docs writes are separated from human-written
regions by markers the generator defines (ADR-0701 decision 4); do not edit them.

Rank by comment volume so the sweep starts where the payoff is, and tell the user the ranking:

```sh
for f in <files>; do
  printf '%s %s\n' "$(grep -cE '^[[:space:]]*(//|#)' "$f")" "$f"
done | sort -rn | head -30
```

Group the resolved files by directory — that is the fan-out unit, because jurisdiction is a
per-directory judgment (`scripts/<tool>/`, `.github/workflows/` and `usecases/<use-case>/` can each have a
README that is a candidate destination).

## Step 2 — Fan out read-only auditors in parallel

For each package group, spawn one auditor via the **Agent tool** (`subagent_type: comment-reviewer`),
all in a **single message with multiple tool calls** so they run concurrently. Give each:

- the package directory and its resolved file list
- the instruction to read `references/audit-prompt.md` in this skill's directory and follow it verbatim
- the repo-root-relative paths of the authoritative sources above

`references/audit-prompt.md` is the auditors' single source of instructions — do not paraphrase it
into the spawn prompt, or the two will drift and the auditors will disagree with each other. It is also
what reconciles the agent with this skill: `comment-reviewer` carries its own diff-scoped taxonomy, and
under this skill the verdict vocabulary and output format come from `audit-prompt.md` instead. Say so
in the spawn prompt.

Each auditor runs **all passes** described in *Why this skill exists* — the per-comment jurisdiction
question and the per-package stock question — over the same files it has already read. The second pass
costs reading no extra material; what it adds is a question, and the findings it produces (verdict
**`集約`**) name a *set* of comments rather than one. Hand each auditor any cross-package cluster from
Step 2.5 that touches its files, so it judges those comments knowing they are repeated elsewhere.

Auditors are **strictly read-only**. They surface verdicts with evidence and a proposed landing
form; they never call `AskUserQuestion` and never write. Approval and every write happen in this
integrator, single-threaded, so parallel auditors cannot contend.

If subagents cannot be spawned in the current environment, follow `references/audit-prompt.md`
inline per package instead; the rest of the flow is unchanged.

## Step 2.5 — Scan for repetition across packages (integrator, mechanical)

Run this in the same message as the fan-out, before the auditors report. It is the last question from
*Why this skill exists*, and it belongs here because no auditor can see another auditor's scope.

Collect the comment lines of every resolved file, normalise away leading markers and indentation, drop
lines shorter than a clause, and report any text that appears at declarations in **more than one
file**:

```sh
for f in <resolved files>; do
  grep -hE '^[[:space:]]*(//|#|--)' "$f" \
    | sed -E 's@^[[:space:]]*(//|#|--)[[:space:]]?@@' \
    | awk -v f="$f" 'length($0) > 30 { print f "\t" $0 }'
done | sort -t$'\t' -k2 \
  | awk -F'\t' '{ n[$2]++; src[$2] = src[$2] "\n    " $1 }
                 END { for (k in n) if (n[k] > 1) print "[" n[k] "] " k src[k] }'
```

The `grep` is load-bearing: without it the pipeline clusters code and blank lines too, and every run
reports one enormous meaningless cluster. That is not a hypothetical — it is what the first draft of
this step did.

The exact pipeline matters less than the property: it is **deterministic and cheap**, so it runs on
every sweep rather than when someone suspects duplication. Tune the length floor to the scope — too
low and boilerplate field comments dominate, too high and a one-line Why slips through.

Each cluster is then resolved by the rule in *The last question*: jurisdiction first (usually `移設` /
`短縮` at every site), `集約` across files only when one declaration genuinely owns the concept. Clusters
whose members all sit in one package belong to that package's auditor; carry the rest yourself.

**A cluster is a finding even when every member is individually correct.** That is the whole point —
each copy already passed jurisdiction on its own, which is why nobody had noticed.

## Step 3 — Aggregate (read-only checkpoint)

Show the full surface before any decision, so the user sees the shape of the sweep rather than being
walked through unbounded one-by-one questions:

```text
settle-comments 検出結果（scope: <X>, 対象 <n> ファイル / <m> パッケージ）

[<package>]  削除 <c> / 短縮 <b> / 不要 <g> / 集約 <e> / 移設 <d> / 維持 <a>
  削減: <行数> 行（うち 経緯 <h> / 日数経過 <i> / 言い直し <j>）
  ...（各 finding: 場所・対象コメント・判定・根拠・着地形）

移設先の内訳: docs/adr/ <p> 件 / usecases/<use-case>/docs/adr/ <q> 件 / usecases/<use-case>/README.md <r> 件 / その他の README <s> 件
集約: <e> 件（対象コメント計 <t> 箇所 / 内訳 重複 <u> ・分散 <v> ・総量過多 <w>）
パッケージ横断の重複: <x> クラスタ（対象コメント計 <y> 箇所 / <z> パッケージにまたがる）
総 finding: <sum>（うち要判断 <k>）。<確認して適用のときだけ「これから 1 件ずつ確認します。」を続ける>

補遺: <auditor が判定を持たずに挙げた気づき。無ければこの行ごと省く>
```

Count a `集約` finding **once**, not once per member comment — it is one decision. Report the member
count alongside it so the size of the edit is visible before anyone approves it.

**Pass the auditors' `補遺` (addendum) through unchanged.** It carries no verdict, so it is not counted, but
dropping it leaves what the auditors noticed with nowhere to go — things this skill cannot detect, such as a
kind baked into an identifier, appear only here.

`維持` findings are reported as a count only — they need no decision, and listing them in full buries
the ones that do. If nothing needs action, say so plainly and stop.

**Put the number of lines cut first.** This skill's result is the amount cut, not the amount written to a
destination.

**In `報告のみ` mode the run ends here**, and the aggregate above is not enough on its own. Render every
non-`維持` finding in full — the evidence, the comment before and after, and for a `移設` the exact prose
proposed for the destination — because no approval loop follows to reveal them one at a time. Close by
saying how to act on the report: re-run with `--apply` for the `削除` / `短縮` / `不要` / `集約`, or in
`確認して適用` for those plus the `移設`. For a `集約`, render every member comment, not just the site that
keeps the content — a reader cannot judge a consolidation from the winner alone.

## Step 4 — Apply (integrator-side)

Not reached in `報告のみ` mode. Between the other two the write itself is identical; what differs is who
approves it, and how much of the verdict set is in play.

### Auto-apply (`自動適用`) — no per-item question

Apply **`削除`**, **`短縮`**, **`不要`**, and **`集約`** as the auditor landed them, in one pass, and report
what was applied. **`削除` by the three kinds of Pass 0 (`経緯` / `日数経過` / `言い直し` (restatement)) is the
core of this mode** — it leaves the least room for judgment, and a mistake costs the least (the deleted
sentence remains in git).

Four exclusions come off that set first:

- **A finding whose comment contradicts the code, or the document it cites** (`誤り/陳腐化`) is
  reported, never applied. Which
  side is wrong — the comment or the code — is not a comment-cleanup call, and deleting the comment
  can erase the only surviving evidence of a bug.
- **A `追記なし` (nothing to add) `移設` is applied only after the integrator opens the destination and
  confirms the content is actually there.** With a human in the loop that claim is checked at approval time;
  unattended, an auditor that misread a section would strip the rationale from the code and point the residue
  at a document that never says it. When the check fails, report the finding instead of applying it.

- **A `不要` is applied only after the integrator opens the `file:line` it names and confirms the fact
  is actually there.** This is the same check as the `追記なし` `移設` below and for the same reason: an
  auditor that misread a test name or a spec section would delete the only place a contract is
  published, and unattended there is nobody to catch it. A `不要` whose named source does not carry
  the fact is reported, not applied — and one that names no source at all is not a finding.

- **A `集約` is applied only at `確度: high`, and only when its members share one file.** `短縮` risks the
  wrong wording at one site; a consolidation additionally picks *which declaration owns the concept*,
  and it has already shrunk the other sites by the time a wrong pick becomes visible. That is markedly
  harder to undo, so anything the auditor itself rated `medium` or `low` is reported for `確認して適用`
  instead of applied. A `集約` whose members span files is withheld for the same reason one level up:
  the pointer has to name a declaration a reader cannot reach by proximity, and whether that
  declaration is really the owner is exactly the judgment a no-question mode cannot make.

A `追記なし` `移設` that survives the check is applied: the destination already states the content, so the
finding is really a `短縮` to the residue plus a link and touches no document. A same-file `集約` likewise
writes no document — it only moves content between comments — which is why it belongs to this mode
at all.

**Do not apply a `移設` that would write to a destination document.** Report those with their count and
proposed landing form, and say that `確認して適用` is where they land. The reason is not caution in
general, it is the ADR question below: whether a rationale becomes a new record or
revises an existing decision is a repository-policy call under ADR-0001 decision 2's revision rule, and a
mode whose contract is "no questions" has no way to ask it. Keeping that one question alive would
break the contract; answering it silently would settle a policy question by generator.

Every guard in this file still holds — an exported Go declaration's doc comment is rewritten rather
than deleted, functional directives are untouched, and the out-of-scope list is out of scope.
`自動適用` removes the question, not the rules.

### Confirm and apply (`確認して適用`) — per-item approval

For each non-`維持` finding, in descending impact order:

1. Present the finding with its evidence and the concrete landing form — show the comment **before**
   and **after** as a diff, and for a `移設` also show the exact prose that will be added to the
   destination document. A verdict the user cannot see the result of is not reviewable.
2. `AskUserQuestion` with the options the auditor surfaced (typically `削除` / `短縮` / `不要` / `移設` /
   `維持` / `判断を保留` (defer). **List the cutting options first** — the order of options creates a default,
   so putting `移設` first makes `移設` the default).
   For a **`不要`**, show the named `file:line` and what it says, not only the comment being dropped —
   the decision is whether that source really carries the fact, and it cannot be made from the
   comment alone.
   A **`集約` is one question covering the whole set**, never one question per member. Splitting it
   produces incoherent outcomes the user never chose — approve the deletions but not the surviving
   site and the Why is gone; approve the survivor but not the deletions and nothing consolidated.
   Offer `集約` / `維持（現状のまま）` / `別の site を本体にする` / `判断を保留`, and show every member.
3. On approval, write in this order — **destination document first, code second**. Reversing it
   creates a window where the rationale exists nowhere, and if the run is interrupted there, the
   reasoning is simply gone. When the auditor found the destination **already states the content**
   (`追記なし`), there is no document write: the finding lands as a `短縮` to the residue plus a link,
   and only the code changes.
4. If the destination is an **ADR**, do not decide the ADR's shape yourself. ADR-0001 decision 2 defines the
   form of revising an accepted ADR. Whether new rationale lands as a new record or revises an existing
   decision is a repository-policy call, not a comment-cleanup call.
   Ask: 「root ADR を新規に起こす」 / 「use-case ADR（`usecases/<use-case>/docs/adr/`）として起こす」 /
   「既存 ADR-NNNN を改訂する」 / 「ADR ではなく README へ」 / 「今回は移設しない」.
   An ADR is a pair of an English canonical and a Japanese translation (ADR-0701 decisions 6 and 7). Write the
   relocated prose in the canonical, and in the same change align the translation with the `sync` of
   `/canonicalize-doc`. If you chose an ADR,
   update the index of the chosen scope (`docs/adr/README.md` for root, `usecases/<use-case>/docs/adr/README.md`
   for a use case) in the same change — the index is the only place where the list of that scope's ADRs
   exists, and when it drifts, readers cannot reach the decision. `make adr-lint` checks that consistency.
5. If the destination is a README and the addition materially changes what the README claims, state that
   whether the README matches the actual code is a separate check. That is the subject of the
   `declaration-drift` lens of `/impl-review`.

In this mode, never batch-apply without per-item confirmation.

**The three kinds of Pass 0, however, are not close calls.** History, time-bound text and restatement are
settled by showing one line of evidence. The time belongs to `移設` and `集約`. Attaching a long explanation
to each of the three kinds and making confirmation heavy reproduces exactly the distortion this skill tries to
avoid: **cutting costs more than relocating**. For the three kinds, show only the evidence and the
before/after, and ask briefly.

## Step 5 — Verify

Run this only when something was written. `報告のみ` has nothing to verify; `自動適用` needs it most,
because no human read the edits one at a time.

- `make ai-go-fmt` when Go was touched.
- *Commands to use* in `AGENTS.md` decides whether to run a check locally. The lints that catch this skill's mistakes run in CI, so
  report them as 「CI で確かめる」, naming the ones that apply: `go-lint` (`revive` catches a doc comment that disappeared where
  the convention requires one), `md-lint` when a Markdown destination was written, `adr-lint` when an ADR was added or revised
  (the index against the bodies, and that every referenced `ADR-NNNN` exists), and `actions-lint` when comments in a workflow or
  `.makefiles/` were touched (deleting something that looked like a comment but was really a directive fails there).
- Re-read each edited comment once: does the residue still stand on its own for someone who does not
  follow the link? A residue that only makes sense after reading the ADR has been cut too far, and
  that failure is invisible to every linter.
- **Count and report the amount cut.** Give the number of lines dropped by `削除` / `短縮` / `不要`. That is
  this skill's result, not the number of lines written to destinations. When the lines relocated exceed the
  lines deleted, the run has most likely **only moved the stock into documents**, so say so.
- After a `集約`, read every file it touched top to bottom rather than each edited site in isolation —
  the finding was about a body of comments, so the check has to be too. Two failures show up only this
  way: the surviving site does not actually carry what the shrunk ones gave up, and a pointer names a
  declaration a reader cannot find from where they are standing. When the members spanned packages,
  read the pointer from the *other* package's side: a reference that is obvious next to the owning
  declaration is often unnavigable from three directories away.

## Explicitly out of scope

- (Not an exclusion) **The `// Name は、〜です。` field comment** — `// Limit は、取得件数の上限です。`
  is exactly "self-evident text" among the three kinds of Pass 0, and **it is a deletion target**.
  `exported` of `revive` requires doc comments on types, functions, methods, variables and constants, but not
  on **each field** of a struct. Deleting one does not fail lint.
  It stays only when it carries something the name cannot — a unit (`// Timeout は秒。`), a bound
  (`// Limit は 0 で無制限。`), the meaning of nil, an invariant the caller must keep. In that case it is not
  `削除` but **`短縮`**, dropping only the part that restates the name.
- **Package overviews** — a `// Package …` comment, wherever it lives. Usage and How belong there.
  This repository has no `doc.go`, and every overview sits at the top of an ordinary source file, so an
  exclusion written by filename excludes nothing. **The description of "the problem it solves" at the top of
  `scripts/<tool>/main.go` falls under this exclusion** — it is the very reason the tool exists, and no other
  document carries it.
  A `集約` does not get to reopen this from the other side: an overview is not a landing site for
  consolidated content either. When the fragments really do add up to a package-level statement, that
  is a `移設` to the package README, which is already a supported destination and is where a reader
  looking for package-level prose goes.
- **Generated regions** (inside terraform-docs markers, `// Code generated ... DO NOT EDIT`).
- **Functional comments / directives** — `//go:generate`, `//nolint`, `//go:build`, `//go:embed`,
  `# tflint-ignore`, `# trivy:ignore`, `#checkov:skip`, `# kics-scan disable`, `# nosemgrep`, shebangs, the `##` help notes in `.makefiles/`. These are not prose.
  **Do not delete the reason and the withdrawal condition attached to a suppression (`//nolint` etc.)** —
  ADR-0501 decision 13 requires them, and deleting them leaves the suppression without its reason.
- **The quality of the destination document itself.** This skill only **appends** to a destination; it does
  not audit what is already there.

## Standalone by design

This skill is invoked in its own right, never from inside another review skill. It is also **not one of the review subjects**: `AGENTS.md` puts it at the end of the implementation, unconditionally, because the judgment only works in the detection context — a run that is still generating code writes prose for free and cannot then assess whether it was earned. `/impl-review` audits the change and `/test-review` the tests; those two are peers asked for separately, and none of the three delegates to any other. A skill that offers to run the next one makes the subjects stop being independently answerable and lets one skill's drift silently drop the others from every flow that went through it.

That independence is also what keeps the sweep stock-level. Nothing hands it a diff, nothing filters which comments its auditors may read, and nothing removes a comment from a package before the stock pass sees it — so the duplication that lives *between* comments stays visible, whether it sits in one file, one package, or across three. A sweep that received only changed regions would be a second diff review wearing the word "stock".

The comment subject therefore has exactly one owner. When a diff's newly added comments need judging, they are judged here, as part of the file they now live in.

## Relationship to the existing reviewers

| | Unit judged | Verdicts | Owns |
| --- | --- | --- | --- |
| `/impl-review` | The change itself | Findings with tiers | ADR conformance / gate discipline / security / correctness / drift between declaration and reality |
| `/test-review` | The tests that pin the change | `修正必須` / `補完推奨` / `再考` / `追加検討` | Test viewpoints |
| **`settle-comments`** (this skill) | **A single comment, the whole stock of a directory, and repetition across directories** | **`削除` / `短縮` / `不要` / `集約` / `移設` / `維持`** | **Cutting waste — drop history, time-bound text and restatement, drop copies that have a guard, and gather duplication into one site. Relocation is the receptacle for the remainder that cannot be cut** |

No review skill carries a comment lens any more, so this is where the whole subject is answered —
both the comments a change just added and the ones the file was already carrying, judged together as
the body they now form.

All user-visible output — findings, questions, proposed prose, summaries — is written in **Japanese**
(ADR-0701 decision 9, `AGENTS.md` *Language*).
