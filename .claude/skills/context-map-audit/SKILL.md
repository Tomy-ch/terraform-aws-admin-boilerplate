---
name: context-map-audit
description: >-
  Detect drift between `docs/context-map.md` and the contact points this repository actually has — a `make contact-points` candidate the map does not place, a map entry whose candidate is gone, and an edge whose cited evidence no longer supports its recorded label — and carry every `未確定` edge into the report. Use it after adding or removing a provider, a backend, a shared parameter or another external dependency, before trusting the map in a design discussion, or on a periodic sweep — 「コンテキストマップは最新か」「地図に載っていない外部との接点がないか」「接触点の棚卸し」. Read-only: it reports and never edits the map, since a divergence can equally mean the map is stale or the code drifted from a decision. Do NOT use it to create or extend the map (`context-map`), or to check a README against the code (`back-prop`).
---

# Context Map Audit

Compares `docs/context-map.md` against the contact points the repository actually has, and reports
where the two disagree.

## Contract

| | |
| --- | --- |
| **Owns** | 地図と `make contact-points` の突き合わせ、3種のずれの報告、未確定の辺の持ち越し |
| **Never** | 地図の書き換え / どちらが誤りかの裁定 / 地図が無いときのベースラインの推測 |
| **Starts when** | 外部への依存が増減したとき、地図に頼る前、定期の棚卸し |
| **Stops when** | 報告を出したとき（書き込みは無い） |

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

- **The edges** — counterpart, direction, label, cited evidence. Keep `未確定` edges; they are real
  entries and can drift like any other.
- **The placed pairs** — every `(種類, 相手)` in 候補の対応, with the edge or 内側 it maps to. Undo the
  one escape (`\|` back to `|`) and read a code span delimited by a longer backquote run as
  Markdown does, before comparing.

Check the map's own shape before comparing: a pair placed more than once, or a placement naming an
edge ID that 辺 does not have, is reported under 地図の形の誤り. This catches a pair moved to an edge that
does not exist; a pair moved to another existing edge passes it and is caught in Step 3.

## Step 2. Re-enumerate (deterministic — do not delegate)

```sh
make contact-points
```

**A non-zero exit stops the audit** and is reported as the result: comparing the map against a partial
enumeration reports every missing candidate as a vanished edge. Reduce the rows to distinct
`(種類, 相手)` pairs, keeping each pair's `file:line` list.

## Step 3. Compare

Three kinds of divergence, kept separate because they ask for different things:

- **地図に無い接触点** — a pair the tool prints that 候補の対応 does not place. Compare the 相手
  exactly as printed. The map understates the surface, and nobody has decided whether this is an
  edge or how it relates.
- **相手が消えた辺** — a pair 候補の対応 places that the tool no longer prints, or an edge none of whose
  pairs remain. The map overstates the surface.
- **根拠が変わった辺** — both present, but the evidence the map cites no longer holds. For a labelled
  edge, ask whether it still supports the label; for a `未確定` edge, ask whether the structural facts
  the map records, the evidence behind each candidate, and the premise of its open question still hold
  (a contract parameter that lost its version is a change even though nobody chose a label). Also
  check that each pair's `file:line` still belongs to the edge it is placed under — a pair moved to
  the wrong existing edge is visible only here. Open each cited `file:line` and the ADR it names: provider shapes now reaching a public
  `variable`, a published contract (a README's 公開契約, a contract parameter) withdrawn or newly added,
  a pair once 内側 whose writer is no longer declared in this repository.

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

State findings as observations. Do not write 「修正してください」「対応必須」 — which side is wrong is not
something this skill knows. Where a finding is actionable, name the skill that would act
(`/context-map --update` for a missing pair) and stop there.

Carry the `未確定` edges into the report every run. An open question that stops being visible stops
being answered.

## AI Modification Scope

- Read: `docs/context-map.md`, the `make contact-points` output and the files it cites, the
  documents the map cites
- Write: nothing. `make contact-points` builds the tool under the gitignored `tmp/`; that is the only
  file it touches, and it is not the map or the source
- Never touch: the map, source code, `AGENTS.md`

## Constraints

- ❌ 地図の書き換え（どちらが誤りかを決めるのは人）
- ❌ 接触点の一覧を本文へ書く（`make contact-points` を実行時に読む。失敗したら止まる）
- ❌ 裁定の文言（「修正してください」「対応必須」「違反」）
- ❌ 地図が無いときにベースラインを推測して比べる
- ❌ 未確定の辺を報告から落とす
- ✅ 3種のずれを分けて報告する（求められることが違うため）
- ✅ 根拠は `file:line`、日本語で報告

## Checklist

- [ ] 地図を読み、辺（未確定を含む）と候補の対応を取り出した
- [ ] `make contact-points` を走らせ、`(種類, 相手)` の集合にした（失敗なら止めて報告）
- [ ] 3種のずれに分けて比べ、根拠の変化を各辺の引用に対して確かめた
- [ ] 日本語で報告した（裁定の文言なし、未確定の辺を毎回載せる）
- [ ] 書き込みなし、commit / push なし
