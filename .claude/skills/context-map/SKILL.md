---
name: context-map
description: >-
  Draft and land this repository's Context Map at `docs/context-map.md` — the one document that characterises every place this repository exchanges a model with something it does not own (the AWS provider, the shared parameters another repository or a human writes, the GitHub OIDC trust, the Slack channel, the application CI that pushes images, the registered domain) using Evans's relationship vocabulary for the edges (Customer-Supplier / Conformist / Open Host Service / Published Language / Anticorruption Layer / Separate Ways). The candidate set comes from `make contact-points`, never from a list in this file. It proposes candidate labels with evidence and asks the user to choose; it NEVER assigns one itself, and an edge may stay `未確定`. Use it when the map is missing or stale, when a new external dependency lands and the map needs an edge, or when someone asks how this repository relates to the systems around it — 「コンテキストマップを作って」「外部との関係を整理して」「接触点を洗い出して」. Do NOT use it to detect drift between the existing map and the repository (`context-map-audit`), to document how one integration works mechanically (the use case's README or ADR), or to restate a use case's public contract (`usecases/<use-case>/README.md`).
argument-hint: '[--update]'
---

# Context Map

Produces `docs/context-map.md`: one page that places every candidate `make contact-points` enumerates,
and characterises the places this repository touches something it does not own — the candidates judged
external, and the consumers found by looking for the inbound direction — using Evans's relationship
vocabulary for the edges. The map's ownership is
[ADR-0701](../../../docs/adr/0701-documentation-ownership-and-language.md) 決定2; it is written in
Japanese as a single document (決定6・7), with no translation pair.

## Contract

| | |
| --- | --- |
| **Owns** | `docs/context-map.md` の作成と辺の追加、辺ごとの根拠と候補の提示 |
| **Never** | ラベルを決める / 接触点の一覧を本文へ書く / 連携の仕組みや公開契約を地図へ写す / commit・push |
| **Starts when** | 地図が無いか古いとき、外部への依存が増えたとき |
| **Stops when** | 辺ごとのラベルの確定（人が選ぶ。保留を選べる） |

## The one thing this skill must not do

**It never chooses a label.** It finds the contact points, states what each one shows, offers the
labels the evidence is compatible with, and stops.

The reason is not caution. Several of Evans's relationships are distinguished by facts that do not
exist in the code. Customer-Supplier and Conformist look identical from inside — both are "we consume
their model" — and differ only in whether the upstream will take our requirements. Partnership needs
a mutual commitment nobody wrote down. Guessing produces a map that reads as researched and is not,
which is worse than no map: **an unlabelled edge invites a decision, and a wrongly labelled edge
closes it.**

Structural facts (does a use case keep the provider's shape out of its public `variable`, is a
contract published in a README or a parameter) can be read and should be stated as evidence.
Relational facts must be asked.

## Vocabulary, read for this repository

The relationships describe who adapts to whom. Read them against the decisions that already shape
each boundary here:

| 語彙 | こちらでの読み |
| --- | --- |
| Conformist | 相手の model にそのまま従う。provider の schema に内部の resource が従う形 |
| Anticorruption Layer | 相手の表現を内側へ漏らさない。provider の表現を公開 `variable` へ通さないこと（[ADR-0204](../../../docs/adr/0204-no-generic-escape-hatch.md)） |
| Published Language | 文書か宣言として公表した契約。ユースケースの公開契約（[ADR-0102](../../../docs/adr/0102-use-case-centric-scope.md) 決定2 の README）、払い出しの契約の parameter |
| Open Host Service | 多くの利用者に向けて設計した入口 |
| Customer-Supplier | 上流が下流の要件を受け入れる関係。上流の側が変えるときに下流と調整する |
| Separate Ways | 責務外と判断して、つながない関係（ADR-0102 決定5・7） |

External Terraform modules are never an edge: [ADR-0205](../../../docs/adr/0205-module-dependency-policy.md)
決定5 forbids them, and `make contact-points` does not list them.

## Step 0. Confirm scope

`AskUserQuestion`, one question:

```text
質問: どこまでを地図に載せますか？
選択肢:
  - 全接触点（既定。地図を作り直す。既に人が決めたラベルは持ち越す）
  - 新規接触点のみ（--update。既存の地図に無い候補だけを辺にする）
```

With `--update`, read the existing map first and carry its edges forward unchanged; only candidates the
map does not yet place reach Step 3. **Never silently re-label an edge a human already decided** — in
either mode.

## Step 1. Enumerate candidates (deterministic — do not delegate)

```sh
make contact-points
```

It prints `<種類>\t<相手>\t<ファイル>:<行>` and exits non-zero when it finds nothing or cannot read its
input. **A non-zero exit stops this skill** — a map drawn from a partial enumeration states that the
missing contact points do not exist. What each kind means, and what the tool deliberately does not
judge, is in `scripts/README.md` (接触点の列挙).

Reduce the rows to the distinct `(種類, 相手)` pairs. That pair set is the unit the map accounts for, and
the unit `/context-map-audit` compares against.

The tool lists candidates, not contact points. Decide for each pair whether a model crosses out of this
repository:

- **External** — the other side is not declared here: the provider and its registry, another
  repository, an identity provider, a chat service, a human who supplies a value through a `make
  setup-*` entry, the registrar of a domain.
- **Internal** — both sides are declared in this repository (one root writes a parameter, another root
  reads it; a root's backend points at the bucket `usecases/state-backend` declares). These are not
  edges, but they are still placed in the map, under 内側として扱う候補, with the declaration that
  writes the other side, so that every pair is accounted for.

Also look for the inbound direction the tool cannot see as a type: who consumes what this repository
publishes (a contract parameter another repository reads, an image repository another repository's CI
pushes to). A map with only outbound edges says this repository is nobody's upstream, which is a claim,
not an omission.

Report the classification before going further. Getting the node set wrong invalidates every label.

## Step 2. Gather evidence per edge

For each external edge, collect what the repository can actually show:

- **Whose vocabulary survives at the boundary?** If the provider's argument shapes or another system's
  identifiers reach a use case's public `variable` / `output`, the edge is conformist in effect
  whatever anyone intended.
- **Is the translation confined?** A public contract stated in this repository's vocabulary, with the
  provider shape kept to `internal/`, is the structural signature of an Anticorruption Layer.
- **Is there a published contract?** A use case README's 公開契約, a versioned contract parameter, a
  documented value shape under `docs/setup/` — the signature of a Published Language.
- **Which direction does the model flow, and who breaks whom?** State what happens here when the other
  side changes shape (a provider major version, a renamed Slack channel, a rotated GitHub repository
  ID).

Cite `file:line` from the enumeration, and the ADR decision that governs the boundary. Evidence the
reader cannot check is not evidence.

## Step 3. Propose candidates — never choose

For each edge, present the labels the evidence is compatible with, and say plainly what the evidence
cannot settle. Phrase the gap as the question a human can answer:

```text
<辺> — 候補: <A> / <B>
  根拠: <file:line と、そこから言えること>
  判別できないこと: <組織的な事実。例「上流にこちらの要件を通せるか」>
```

If the evidence is compatible with exactly one label, say so — but still confirm it. A single
compatible label is a strong reading of structure, not a decision about a relationship.

## Step 4. Confirm each edge

`AskUserQuestion` per edge, options being the candidate labels plus 「保留（未確定として地図に残す）」.
Batch at most 4 edges per call.

**Keep 保留 available and mean it.** An edge recorded as undecided, with its evidence and its open
question, is a correct map entry. It tells the next reader exactly what to find out. Forcing a label to
avoid a blank is how a map stops being trustworthy. When nobody who can answer is present, record every
edge as 未確定 rather than answering on their behalf.

## Step 5. Write the map

Write `docs/context-map.md` in Japanese:

- **節点** — this repository, and each external counterpart, with one line on what it is.
- **辺** — counterpart / direction (上流・下流) / label or `未確定` / candidates and the open question
  when undecided / evidence `file:line` and the governing ADR / what changes here if the other side
  moves.
- **候補の対応** — every distinct `(種類, 相手)` pair from Step 1, each mapped to one edge or to 内側
  with the declaration that writes the other side. Write the 相手 exactly as the tool printed it,
  inside backquotes, with each `|` written as `\|` (the audit undoes it before comparing; a 相手
  that contains a backquote takes a longer backquote run as its delimiter, as Markdown code spans do), so the pair can be compared mechanically. Each pair is placed exactly once, and each
  edge ID it names exists in 辺. A pair the map does not place is what
  `/context-map-audit` reports first.
- **図** — a mermaid diagram of nodes and labelled edges, no styling beyond the labels.
- **この地図が覆わないもの** — what is deliberately excluded and why: use case to use case contracts
  (owned by each `usecases/<use-case>/README.md`, linked rather than restated), external modules
  (always zero, ADR-0205 決定5).

Keep the prose about *relationships*. How an integration works mechanically belongs to the use case's
README or ADR; link, do not restate. Do not write history or dates into the map (ADR-0701 決定3).

## Step 6. Closing

Report in Japanese: the edges landed, the edges left `未確定` with their open questions, and the pairs
placed as 内側. No commit, no push.

## AI Modification Scope

- Read: the `make contact-points` output, the files it cites, `usecases/*/README.md`,
  `usecases/*/docs/adr/**`, `docs/adr/**`, `docs/setup/**`, `providers/providers.toml`
- Write: `docs/context-map.md` only
- Never touch: ADRs, source code, generated files, `AGENTS.md`

## Constraints

- ❌ ラベルをスキルが決める（構造から読めるのは候補まで。関係は人が決める）
- ❌ 「未確定」を潰すために推測でラベルを埋める
- ❌ 接触点の一覧を本文へ書く（`make contact-points` を実行時に読む。失敗したら止まる）
- ❌ 連携の仕組みや公開契約を地図へ写す（関係だけを書き、README と ADR へリンクする）
- ❌ commit / push
- ✅ 辺ごとに `file:line` の根拠と、構造からは判別できないことの明示
- ✅ 列挙のすべての `(種類, 相手)` を、辺か内側のどちらかに置く
- ✅ 地図は日本語の1本

## Checklist

- [ ] スコープを `AskUserQuestion` で確認（`--update` は既存の辺を持ち越す）
- [ ] `make contact-points` を走らせ、`(種類, 相手)` を外と内側に分けた一覧を先に提示
- [ ] 辺ごとに構造の根拠を `file:line` で集め、判別できないことを言葉にした
- [ ] 候補の提示 → 辺ごとに人が確定（保留を選べる状態を保つ）
- [ ] `docs/context-map.md` を書き、すべての `(種類, 相手)` を候補の対応に置いた
