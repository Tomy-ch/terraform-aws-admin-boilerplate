---
name: research
description: >-
  Compare genuinely open design, technology or operational choices (「選択肢を出して」), or check for an existing decision or structural precedent with --stage=dissolve. Use --sources=repo for repository evidence only and --axes for caller-supplied criteria. Use repo-truth for disputed current behavior and the review skills for diffs.
---

# Research

Turn an open question into a decision a human can actually make — or into the finding that it was
never open.

## When to Use

- A design, technology, or operational choice is open and nobody has picked yet.
- Someone asks for options, or asks what the normal approach is.
- A decision is being reconsidered and needs its trade-offs laid out again.

Do NOT use it to establish what the repository currently does (`$repo-truth` first), or to review a
diff (`$impl-review` / `$test-review` / `$settle-comments`).

## Contract

| | |
| --- | --- |
| **Owns** | The comparison of an undecided question, fixing the evaluation axes, the recommendation and its reversal conditions, presenting what has to be decided |
| **Never** | Adoption / ADR approval / implementation / fabricating options to reach a count / fabricating sources or figures |
| **Starts when** | A choice is open and nobody has decided it yet |
| **Stops when** | The current state is unclear (go to `$repo-truth`), an ADR / spec already decides it, or external information cannot be confirmed |

## Why this exists

Three failure modes make a comparison worse than no comparison, and all three look like diligence.

**The axes get reverse-engineered from the answer.** Once a preferred option exists, the criteria
that favour it are the ones that get written down. Fixing the axes first is the only defence, and it
has to happen before any option is named.

**Cost picks the answer.** "That would mean touching 30 files" quietly becomes the deciding argument.
`AGENTS.md`'s *What to recommend* section is explicit that on this repository quality and consistency
outrank the cost of reaching them, and that the cost is stated so a human can decline the scope while
keeping the direction. Stating the cost is required; letting it choose is not.

**Evidence gets manufactured.** A benchmark number, a version, a "commonly recommended" — each is
easy to produce and hard to notice as invented. An unverified claim in a comparison's confident
register becomes the basis of a decision nobody can trace back.

There is also a fourth thing this skill exists to prevent, which is subtler: **answering a question
that was never open.** See Step 1.

## Arguments

| Argument | Effect |
| --- | --- |
| `--stage=full` *(default)* | Run through to a recommendation |
| `--stage=dissolve` | Run Steps 0-1 only and stop — is it already decided, is there an isomorphic precedent? |
| `--sources=repo` | Repo evidence only; make no external claim rather than an unverified one |
| `--sources=external` *(default)* | External lookup permitted, cited per the Sources section |
| `--axes=<csv>` | The caller fixes the evaluation axes; Step 2 adopts them instead of choosing |

`--stage=dissolve` is the cheap mode and often the whole answer: most questions that arrive here are
either settled already or structurally identical to something the codebase solved. Reach for it when
the ask is "is this even an open question?" — and report the dissolution as a result, not as a failure
to compare.

`--sources=repo` is the honest mode when lookup is unavailable. It is not a degraded run; it is a run
that declines to guess, and it must say which claims it therefore could not make.

## Step 0 — Establish that the question is actually open

A comparison built on a wrong premise about the current code is worse than no comparison, because it
looks decidable.

Before anything else, establish the current state — what exists, what constrains it, whether a
decision already stands in `docs/adr/` or `usecases/<use-case>/docs/adr/`. If that state is unclear or contested,
**stop and say so**: the user should run `$repo-truth` first. Do not invoke it yourself and do not
paper over the gap with an assumption, because the assumption then silently shapes every option.

If an ADR or spec already decides this, that is the answer. Report it, note whether the reasoning
still holds, and stop. Re-opening a settled decision is a human's call — `AGENTS.md` is explicit that
a precedent is not an authorization.

**Look for that decision by concern, not by keyword.** `AGENTS.md` states plainly that searching the
index for your feature's words is not enough, because a document is named for the concern it owns.
Read the entries in `docs/adr/README.md` — **the only place the list of repository-wide ADRs exists** — and pick by what
each one governs. If you are touching a use case, `usecases/<use-case>/docs/adr/` binds with the same force
(ADR-0001 decisions 12-14). A decision missed this way does not
surface as an error — it surfaces as a comparison that re-litigates something already settled, which
is the most expensive output this skill can produce.

## Step 1 — Look for an isomorphic mechanism first

Before treating this as a design question, check whether the repository already solves a structurally
identical problem somewhere else. When it does, placement, construction, and call-site are already
decided by that precedent, and scoring options would be inventing a branch that does not exist.

This is the cheapest step and the most frequently skipped one. For an operations mechanism, search the existing
tools in `scripts/` first; for a use case, search inside the same `usecases/<use-case>/` first (`AGENTS.md` *Working procedure* 3). Read the owning
`README.md` at runtime rather than reasoning from the shape of the problem.

**Not consolidating merely because of duplication** (ADR-0205 decision 11) **is different from writing something twice without noticing the duplication.**
This step looks for the latter.

**An isomorphic mechanism is found by its shape, which means a keyword search will not find it.** It
solves a different domain problem with the same structure, so it shares no vocabulary with the
question — a tool that checks image pins can share its structure with one that checks action pins.
Enumerate what a layer actually contains and look at each one's shape; do not grep for the concept.

**If a tool that looks things up by structure exists, this is where to use it** — a precedent that shares no
word with the question is the one case text search structurally cannot reach. **This repository has no such index yet.**
Without one, this step substitutes enumeration: list the candidate areas (the tools in `scripts/`, `usecases/<use-case>/`)
with `ls` and look at the shape of each one. **Do not grep for the concept** — it is a means known not to reach.

Confirm any candidate in source before calling it isomorphic — structural closeness does not mean it solves
a problem of the same shape. If you could not run the structural sweep, say so — a sweep that did not run
is a fact that weakens the claim "there is no precedent".

That asymmetry sets the burden of proof. "I found one" is verifiable by inspection, so it needs no
frontier. "There is none" is a claim about the packages you did not open, so say which layers were
enumerated — and if the sweep was partial, present the options as *provisional pending that check*
rather than asserting the branch is real.

Say plainly when it applies:

> No design branch. `<X>` is isomorphic to the existing `<Y>`, and placement, construction, and call-site are settled by that precedent.

Scoring axes are what you reach for when this step finds nothing — and finding nothing is a claim
that has to be earned, because manufacturing a design branch that the codebase already settled is
exactly the failure this step exists to prevent.

## Step 2 — Fix the evaluation axes, then stop touching them

Choose the axes for *this* question and write them down before naming a single option.

Decide the evaluation axes from the nature of the question and from what the user specified. For an AWS configuration,
fit with the official implementations and the ADRs is a candidate; for a use case boundary, the impact on the public contract;
for the side that receives the template, the consistency of the initial state. Record why each axis you adopted matters to this decision.

**Write down the axes you did not raise, too.** An axis can be absent because the question does not
turn on it, or because this run could not source it — `--sources=repo` removes the industry-practice
axis outright, and a reader who is shown four axes has no way to tell which of the two happened. The
comparison's shape is itself a claim about what mattered.

Consider the snapshot a new project receives when it adopts the template.
Weigh each option for someone who has never seen this repository and will never read its git log.
`AGENTS.md`'s *What to recommend* section governs this.

## Step 3 — Enumerate options — the count is not the point

Enumerate the options the question actually has. Three is a common number and not a requirement:
a do-it / do-not question has two, and inventing a third to fill the shape produces a straw man that
makes the comparison look more considered than it is. A question with five genuinely distinct
approaches gets five; compress by merging near-duplicates, never by dropping one that differs.

Per option, and against the axes fixed in Step 2:

| Field | What it must contain |
| --- | --- |
| `案` (option) | A name that says what it is, not "Option A" |
| `利点` / `欠点` (advantages / disadvantages) | Consequences, not adjectives |
| `リスク` (risk) | Failure mode, migration, operational burden, security, lock-in |
| `既存構造との整合` (fit with the existing structure) | Which ADR decisions it touches and where it spreads. Whether it hits a trip-wire (external module dependency / Generic Escape Hatch / weakening a safe-side setting) |
| `コスト` (cost) | Files touched, what breaks for whom, what must be regenerated — stated, never weighted into the verdict |

Measure the blast radius by tracing the references to what would change — modules, variables, outputs, make targets, and so on.
Open the candidate files, confirm the actual call sites and the spread into generated artifacts, and state the count.

When a cost genuinely could not be measured, it goes under `未確認` with what measuring it would
change — not into the cost field hedged with a qualifier. A hedged number still reads as a number,
and it is the one the reader carries into the decision.

## Step 4 — Recommend, and say what would reverse it

**Give a recommendation.** A comparison handed over without one returns the work to the person who
asked; on this repository the expectation is that the recommendation arrives with the options, not
after being asked for.

Then write the reversal conditions — the facts that, if different, would change the answer. This is
what makes a recommendation overturnable by evidence instead of by argument, and it is also the
honest record of what you were unsure about:

> This recommendation holds as long as `<premise>` holds. If `<condition>`, B becomes the better option.

## Step 5 — Answer in this contract

Always this shape, in Japanese. Lead with the recommendation; the comparison is the support.

```markdown
## 問題
<何を決めようとしているか、1〜2 文>

## 前提
- <置いた仮定と、それが崩れたときの影響>

## 評価軸
- <軸> — <なぜこの問いでこの軸なのか>
- 立てなかった軸: <軸> — <なぜこの問いでは立てられない / 関係しないのか>

## 選択肢
### <案の名前>
- 利点 / 欠点 / リスク / 既存構造との整合 / コスト

## 推奨
<どれを、なぜ>

## 推奨が変わる条件
- <この事実が違えば結論が変わる>

## 未確認
- <測れなかったコスト / 確認できなかった主張> — <なぜ測れなかったか、測れば何が変わるか>

## 決めるべきこと
- <人間が決める事項> — 記録先: ADR / issue / spec のどれか

## 出典
- <発行主体> 「<資料名>」 <URL> （参照 <日付>）
```

When only part of the question could be researched, return that part and name the rest as
unresearched. A precise partial comparison beats a complete-looking one.

## Sources

Every external claim carries publisher, title, URL, and access date. Prefer primary and official
material — the project's own documentation, a specification, a release note — over secondary
summaries.

For a question that compares AWS configurations, consult first the sources that [ADR-0206](../../../docs/adr/0206-official-implementations-as-reference.md) decision 3 defines as "official",
and ground the evaluation axes there too. The precedence among sources is owned by [ADR-0207](../../../docs/adr/0207-default-value-policy.md) decision 3.
Do not use any other commentary alone as the basis of a decision (ADR-0206 decision 4).

When lookup is unavailable, or a claim cannot be confirmed, **say it is unverified and lower the
confidence of anything resting on it**. Never produce a benchmark figure, a version number, a
deprecation date, or a citation you did not read. A fabricated source is not a small error here: it
is indistinguishable from a real one at the moment a decision is made, and it survives into the ADR.

For an in-repository claim, cite the path and the symbol, never a line number.

## Standalone by design

This skill produces `決めるべきこと` and stops. It does not adopt an option, write an ADR, file an
issue, or start implementing — and it does not invoke anything that does so in its place.

The gap between a recommendation and a decision is the whole point of the step. A recommendation that
flows straight into implementation was never reviewed by anyone; `AGENTS.md` puts architecture,
domain, and policy decisions behind a human gate precisely so that the option surviving to code is
one somebody chose. What follows is human approval; do not start implementing before that approval.

## Do / Do NOT

- ✅ Establish the current state first; stop and ask for `$repo-truth` when it is unclear.
- ✅ Report an existing ADR / spec decision as the answer when one already stands.
- ✅ Search `docs/adr/README.md` by concern, never by the feature's words.
- ✅ Look for an isomorphic mechanism before treating the question as a design branch — by shape, by
  enumerating what a layer holds, not by grepping the concept.
- ✅ Enumerate structural precedents and trace references to measure impact. Confirm both in source.
- ✅ Say which layers were enumerated before asserting no precedent exists; mark the options
  provisional when the sweep was partial or references could not be traced.
- ✅ Fix the evaluation axes before naming any option, and justify each axis — including the ones
  you did not raise, and why.
- ✅ Put a cost you could not measure under `未確認` with what measuring it would change, never
  into the cost field as a hedged number.
- ✅ Weigh options for the reader adopting the template, not for this repository's history.
- ✅ State cost plainly, as information, alongside the recommendation.
- ✅ Give a recommendation with its basis, and the conditions that reverse it.
- ✅ Cite publisher, title, URL, and access date for every external claim.
- ✅ Answer in Japanese.
- ❌ Manufacture an option to reach a target count, or drop one that genuinely differs.
- ❌ Choose the axes after the preferred option is known.
- ❌ Let cost decide the recommendation.
- ❌ Invent a benchmark, a version, a date, or a citation; present an unverified claim as verified.
- ❌ Adopt an option, write an ADR, file an issue, or implement anything.
- ❌ Assert that no precedent exists off a keyword search, or off layers you did not enumerate.
- ❌ Re-open a settled decision on your own initiative.
- ❌ Chain into `$repo-truth`, or into a skill that starts implementing.

## Checklist

- [ ] `--stage` / `--sources` resolved; under `repo` the unmakeable claims were named.
- [ ] Current state established, or the run stopped with `$repo-truth` named as the next step.
- [ ] `docs/adr/README.md` read by concern; a standing decision reported as
      the answer if one exists.
- [ ] Isomorphic-mechanism check done by shape over enumerated layers; "no design branch" reported
      when it applies, and the enumerated scope stated when claiming none exists.
- [ ] Evaluation axes fixed and justified before any option was named; axes deliberately not
      raised are listed with the reason.
- [ ] Costs and claims that could not be established are under `未確認`, not hedged inline.
- [ ] Options enumerated by what the question has, not to a target count.
- [ ] Each option carries consequences, risk, structural fit, and a stated cost.
- [ ] Recommendation given with its basis, and reversal conditions written.
- [ ] External claims sourced with publisher / date / URL; unverified ones labelled and discounted.
- [ ] `決めるべきこと` names the decisions and where each is recorded.
- [ ] Nothing adopted, filed, written, or implemented; no skill chained.
