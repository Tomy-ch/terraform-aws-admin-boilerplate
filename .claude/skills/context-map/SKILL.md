---
name: context-map
description: >-
  Draft and land this repository's Context Map at `docs/context-map.md` — the one document that characterises every place this repository exchanges a model with something it does not own (the AWS provider, the shared parameters another repository or a human writes, the GitHub OIDC trust, the Slack channel, the application CI that pushes images, the registered domain) using Evans's relationship vocabulary for the edges (Customer-Supplier / Conformist / Open Host Service / Published Language / Anticorruption Layer / Separate Ways). The candidate set comes from `make contact-points`, never from a list in this file. It proposes candidate labels with evidence and asks the user to choose; it NEVER assigns one itself, and an edge may stay `undecided`. Use it when the map is missing or stale, when a new external dependency lands and the map needs an edge, or when someone asks how this repository relates to the systems around it — 「コンテキストマップを作って」「外部との関係を整理して」「接触点を洗い出して」. Do NOT use it to detect drift between the existing map and the repository (`context-map-audit`), to document how one integration works mechanically (the use case's README or ADR), or to restate a use case's public contract (`usecases/<use-case>/README.md`).
argument-hint: '[--update]'
---

# Context Map

Produces `docs/context-map.md`: one page that places every candidate `make contact-points` enumerates,
and characterises the places this repository touches something it does not own — the candidates judged
external, and the consumers found by looking for the inbound direction — using Evans's relationship
vocabulary for the edges. The map's ownership is
[ADR-0701](../../../docs/adr/0701-documentation-ownership-and-language.md) decision 2. It is an English canonical with a Japanese translation (the `.ja.md` beside it)
(decisions 6 and 7), and both are written or synced through `/canonicalize-doc` in the same change.

## Contract

| | |
| --- | --- |
| **Owns** | Creating `docs/context-map.md` and adding edges; presenting the evidence and candidates per edge |
| **Never** | Decide a label / write the list of contact points into the body / copy the mechanics of an integration or a public contract into the map / commit or push |
| **Starts when** | The map is missing or stale; an external dependency is added |
| **Stops when** | Confirming the label of each edge (a human chooses; `保留` (defer) can be chosen) |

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

| Term | Reading here |
| --- | --- |
| Conformist | Follow the other side's model as is. The shape where internal resources follow the provider's schema |
| Anticorruption Layer | Do not let the other side's representation leak inside. Not passing the provider's representation through to a public `variable` ([ADR-0204](../../../docs/adr/0204-no-generic-escape-hatch.md)) |
| Published Language | A contract published as a document or a declaration. A use case's public contract (the README of [ADR-0102](../../../docs/adr/0102-use-case-centric-scope.md) decision 2), the parameter of a handoff contract |
| Open Host Service | An entry point designed for many consumers |
| Customer-Supplier | A relationship where the upstream accepts the downstream's requirements. The upstream coordinates with the downstream when it changes |
| Separate Ways | A relationship judged out of scope and not connected (ADR-0102 decisions 5 and 7) |

External Terraform modules are never an edge: [ADR-0205](../../../docs/adr/0205-module-dependency-policy.md)
decision 5 forbids them, and `make contact-points` does not list them.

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

It prints `<kind>\t<counterpart>\t<file>:<line>` (kind, counterpart, file, line) and exits non-zero when it finds nothing or cannot read its
input. **A non-zero exit stops this skill** — a map drawn from a partial enumeration states that the
missing contact points do not exist. What each kind means, and what the tool deliberately does not
judge, is in `scripts/README.md` (the section on enumerating contact points, 「接触点の列挙」).

Reduce the rows to the distinct `(kind, counterpart)` pairs. That pair set is the unit the map accounts for, and
the unit `/context-map-audit` compares against.

The tool lists candidates, not contact points. Decide for each pair whether a model crosses out of this
repository:

- **External** — the other side is not declared here: the provider and its registry, another
  repository, an identity provider, a chat service, a human who supplies a value through a `make
  setup-*` entry, the registrar of a domain.
- **Internal** — both sides are declared in this repository (one root writes a parameter, another root
  reads it; a root's backend points at the bucket `usecases/state-backend` declares). These are not
  edges, but they are still placed in the map, under `Candidates treated as internal`, with the declaration that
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
- **Is there a published contract?** A use case README's `公開契約` (public contract), a versioned contract parameter, a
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

`AskUserQuestion` per edge, options being the candidate labels plus 「保留（未確定として地図に残す）」 (defer: leave it in the map as undecided).
Batch at most 4 edges per call.

**Keep `保留` (defer) available and mean it.** An edge recorded as undecided, with its evidence and its open
question, is a correct map entry. It tells the next reader exactly what to find out. Forcing a label to
avoid a blank is how a map stops being trustworthy. When nobody who can answer is present, record every
edge as `undecided` rather than answering on their behalf.

## Step 5. Write the map

Write `docs/context-map.md` as the English canonical, with the H1 "Context map", and produce its Japanese
translation (the `.ja.md` beside it) with `/canonicalize-doc` in the same change. The canonical has these sections:

- **`Nodes`** — this repository, and each external counterpart, with one line on what it is.
- **`Edges`** — counterpart / direction (`upstream` / `downstream`) / label or `undecided` / candidates and the open question
  when undecided / evidence `file:line` and the governing ADR / what changes here if the other side
  moves.
- **`Candidate mapping`** — every distinct `(kind, counterpart)` pair from Step 1, each mapped to one edge or to `internal`
  with the declaration that writes the other side. Write the counterpart exactly as the tool printed it, byte for byte,
  inside backquotes, with each `|` written as `\|` (the audit undoes it before comparing; a counterpart
  that contains a backquote takes a longer backquote run as its delimiter, as Markdown code spans do), so the pair can be compared mechanically. Each pair is placed exactly once, and each
  edge ID it names exists in `Edges`. A pair the map does not place is what
  `/context-map-audit` reports first.
- **`Diagram`** — a mermaid diagram of nodes and labelled edges, no styling beyond the labels.
- **`What this map does not cover`** — what is deliberately excluded and why: use case to use case contracts
  (owned by each `usecases/<use-case>/README.md`, linked rather than restated), external modules
  (always zero, ADR-0205 decision 5).

Keep the prose about *relationships*. How an integration works mechanically belongs to the use case's
README or ADR; link, do not restate. Do not write history or dates into the map (ADR-0701 decision 3).

## Step 6. Closing

Report in Japanese: the edges landed, the edges left `undecided` with their open questions, and the pairs
placed as `internal`. No commit, no push.

## AI Modification Scope

- Read: the `make contact-points` output, the files it cites, `usecases/*/README.md`,
  `usecases/*/docs/adr/**`, `docs/adr/**`, `docs/setup/**`, `providers/providers.toml`
- Write: `docs/context-map.md` and its translation (the `.ja.md` beside it) only
- Never touch: ADRs, source code, generated files, `AGENTS.md`

## Constraints

- ❌ The skill decides a label (structure can be read only as far as candidates; a human decides the relationship)
- ❌ Fill in a label by guessing to get rid of `undecided`
- ❌ Write the list of contact points into the body (read `make contact-points` at run time; stop if it fails)
- ❌ Copy the mechanics of an integration or a public contract into the map (write only the relationship, and link to the README and the ADR)
- ❌ commit / push
- ✅ For each edge, `file:line` evidence and an explicit statement of what the structure cannot settle
- ✅ Place every `(kind, counterpart)` of the enumeration either on an edge or under `internal`
- ✅ The map is an English canonical with its Japanese translation, both written or synced through `/canonicalize-doc` in the same change

## Checklist

- [ ] Confirm the scope with `AskUserQuestion` (`--update` carries existing edges forward)
- [ ] Run `make contact-points` and first present the list of `(kind, counterpart)` split into external and `internal`
- [ ] For each edge, gather the structural evidence as `file:line` and put into words what cannot be settled
- [ ] Present the candidates → a human confirms each edge (keep `保留` selectable)
- [ ] Write `docs/context-map.md` and place every `(kind, counterpart)` in `Candidate mapping`
- [ ] Write or sync the translation (the `.ja.md` beside the map) with `/canonicalize-doc` in the same change
