---
name: context-map-audit
description: >-
  Detect drift between `docs/context-map.md` and the contact points this repository actually has — a `make contact-points` candidate the map does not place, a map entry whose candidate is gone, and an edge whose cited evidence no longer supports its recorded label — and carry every `undecided` edge into the report. Use it after adding or removing a provider, a backend, a shared parameter or another external dependency, before trusting the map in a design discussion, or on a periodic sweep — 「コンテキストマップは最新か」「地図に載っていない外部との接点がないか」「接触点の棚卸し」. Read-only: it reports and never edits the map, since a divergence can equally mean the map is stale or the code drifted from a decision. Do NOT use it to create or extend the map (`context-map`), or to check a README against the code (`back-prop`).
---

# Context Map Audit

Compares `docs/context-map.md` against the contact points the repository actually has, and reports
where the two disagree.

## Contract

| | |
| --- | --- |
| **Owns** | Matching the map against `make contact-points`, reporting the three kinds of divergence, carrying `undecided` edges forward |
| **Never** | Rewrite the map / rule on which side is wrong / guess a baseline when there is no map |
| **Starts when** | External dependencies are added or removed; before relying on the map; a periodic sweep |
| **Stops when** | The report is out (there are no writes) |

## Why this is read-only

A divergence has two readings and this skill cannot tell them apart. Either the map went stale, or the
code drifted away from a relationship someone decided on. **Editing the map would silently pick the
first reading every time** — and the second is the one that matters, because it means a decision is
being violated rather than merely out of date.

Report the disagreement and its evidence. Whether the map or the code is the error is the maintainer's
call.

## Step 1. Load the map

Read `docs/context-map.md`. If it does not exist, say so and point at `/context-map` — an absent map is
not a finding this skill can report on, and inventing a baseline defeats the purpose.

Extract two sets:

- **The edges** — counterpart, direction, label, cited evidence. Keep `undecided` edges; they are real
  entries and can drift like any other.
- **The placed pairs** — every `(kind, counterpart)` pair in `Candidate mapping`, with the edge or `internal` it maps to. Undo the
  one escape (`\|` back to `|`) and read a code span delimited by a longer backquote run as
  Markdown does, before comparing.

Check the map's own shape before comparing: a pair placed more than once, or a placement naming an
edge ID that `Edges` does not have, is reported under errors in the map's shape (`地図の形の誤り`). This catches a pair moved to an edge that
does not exist; a pair moved to another existing edge passes it and is caught in Step 3.

## Step 2. Re-enumerate (deterministic — do not delegate)

```sh
make contact-points
```

**A non-zero exit stops the audit** and is reported as the result: comparing the map against a partial
enumeration reports every missing candidate as a vanished edge. Reduce the rows to distinct
`(kind, counterpart)` pairs, keeping each pair's `file:line` list.

## Step 3. Compare

Three kinds of divergence, kept separate because they ask for different things:

- **Contact points missing from the map** (`地図に無い接触点`) — a pair the tool prints that `Candidate mapping` does not place. Compare the counterpart
  exactly as printed, byte for byte. The map understates the surface, and nobody has decided whether this is an
  edge or how it relates.
- **Edges whose counterpart is gone** (`相手が消えた辺`) — a pair `Candidate mapping` places that the tool no longer prints, or an edge none of whose
  pairs remain. The map overstates the surface.
- **Edges whose evidence changed** (`根拠が変わった辺`) — both present, but the evidence the map cites no longer holds. For a labelled
  edge, ask whether it still supports the label; for an `undecided` edge, ask whether the structural facts
  the map records, the evidence behind each candidate, and the premise of its open question still hold
  (a contract parameter that lost its version is a change even though nobody chose a label). Also
  check that each pair's `file:line` still belongs to the edge it is placed under — a pair moved to
  the wrong existing edge is visible only here. Open each cited `file:line` and the ADR it names: provider shapes now reaching a public
  `variable`, a published contract (a README's `公開契約` (public contract), a contract parameter) withdrawn or newly added,
  a pair once `internal` whose writer is no longer declared in this repository.

The first two are mechanical set differences. The third is the one worth the run: it looks fine until
someone relies on the label.

## Step 4. Report (Japanese, read-only)

```text
context-map-audit 結果（辺 <N> 件 / 地図の候補 <P> 件 / 列挙の候補 <M> 件）

[地図の形の誤り] <n> 件
  <種類> <相手> — <重複している / 辺に無い ID>

[地図に無い接触点] <n> 件
  <種類> <相手> — <file:line>

[相手が消えた辺] <n> 件
  <種類> <相手>（<辺>）— 地図の記載 / 現状

[根拠が変わった辺] <n> 件
  <辺> — 記録したラベル: <L か 未確定>
    地図の根拠: <引用されている file:line>
    現状: <その根拠がどう変わったか>

[未確定のまま残っている辺] <n> 件
  <辺> — <地図に書かれた未解決の問い>

総計: 形の誤り <n>, 追加の候補 <n>, 消滅 <n>, 根拠の変化 <n>, 未確定 <n>
```

State findings as observations. Do not write 「修正してください」「対応必須」 ("please fix", "action required") — which side is wrong is not
something this skill knows. Where a finding is actionable, name the skill that would act
(`/context-map --update` for a missing pair) and stop there.

Carry the `undecided` edges into the report every run. An open question that stops being visible stops
being answered.

## AI Modification Scope

- Read: `docs/context-map.md`, the `make contact-points` output and the files it cites, the
  documents the map cites
- Write: nothing — neither the map nor the source. Starting `make contact-points` creates, updates and
  prunes build artifacts under the gitignored `tmp/`
- Never touch: the map, source code, `AGENTS.md`

## Constraints

- ❌ Rewrite the map (a human decides which side is wrong)
- ❌ Write the list of contact points into the body (read `make contact-points` at run time; stop if it fails)
- ❌ Wording that rules (「修正してください」「対応必須」「違反」)
- ❌ Guess a baseline and compare when there is no map
- ❌ Drop `undecided` edges from the report
- ✅ Report the three kinds of divergence separately (because each asks for something different)
- ✅ Evidence as `file:line`; report in Japanese

## Checklist

- [ ] Read the map and extracted the edges (including `undecided` ones) and `Candidate mapping`
- [ ] Ran `make contact-points` and reduced it to the set of `(kind, counterpart)` pairs (on failure, stop and report)
- [ ] Compared in the three kinds of divergence, and checked evidence changes against each edge's citations
- [ ] Reported in Japanese (no ruling wording; `undecided` edges included every time)
- [ ] No writes, no commit / push
