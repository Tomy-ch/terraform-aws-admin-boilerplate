---
name: canonicalize-doc
description: >-
  Create or sync the English-canonical `X.md` / Japanese-translation `X.ja.md` pair that ADR-0701 decisions 6-7 require for every Markdown document — ADRs, READMEs, `docs/**`, skills, agent definitions, `AGENTS.md`. Two directions: migrate (move today's Japanese into `X.ja.md` with `git mv`, then write the English `X.md`) and sync (the canonical changed; bring `X.ja.md` back in line). It keeps headings, code blocks, link targets, generated regions and markers 1:1, writes the translation note and no frontmatter on the translation, and leaves the verdict of `make doc-pair-lint` to CI. Use it whenever a document is added or edited (the same change must update both sides), when an area of the tree is being migrated to pairs, or on 「訳を作って」「対を合わせて」「英語の正本にして」「canonicalize-doc」. It is also the one exception to "never read `*.ja.md`": it may read the single pair it was pointed at, for the duration of the run. Do NOT use it to decide what a document says (the owning document per ADR-0701 decision 2; README listings are `sync-readme`), to change a decision while translating an ADR (that is a stop point under ADR-0001 decision 2), or for documents the exemption list in the doc-pair declaration names.
---

# Canonicalize Doc

Create or sync the pair of a document's English canonical `X.md` and its Japanese translation `X.ja.md`. The canonical source of the rules is
[ADR-0701](../../../docs/adr/0701-documentation-ownership-and-language.md) decisions 6-9; do not copy them here.
This skill owns only the procedure, and how to protect the part the check does not examine (the meaning of the translated text).

## Shape of a pair (what the check examines)

`make doc-pair-lint` checks it. The doc-pair-lint row in `scripts/README.md` owns what it checks. Keep the following
shape by hand; if any part breaks, the check fails.

- Place the translation in the same directory as the canonical, as `<name>.ja.md`. The canonical does not link to the translation.
- The first non-empty line of the translation is a quoted note that names the canonical.

  ```markdown
  > このファイルは `SKILL.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。スキル（役）としては読み込まれません。
  ```

  A translation of a skill or agent definition appends "スキル（役）としては読み込まれません。" to the end.
- **A translation has no frontmatter.** If a `.ja.md` in `.claude/agents/` has frontmatter, Claude Code
  loads it as a role (measured). A skill's `name` / `description` are in English and go only in the canonical's frontmatter.
- Keep the sequence of heading levels, code blocks (fence language tag and content bytes), the sequence of link targets, generated regions and their contents,
  and `sample:` markers the same in the canonical and the translation. **Do not translate code blocks** — copy them as is, including the comments inside.
- The doc-pair declaration (`.agents/doc-pair/doc-pair.toml`) owns the documents without a translation (exemptions) and the untranslated areas under migration.

## When to Use

- In a change that adds or edits a document, bring the other side in line (ADR-0701 decision 7: change both sides in the same change, canonical first).
- Migration: turn a document that still has only one Japanese file into a pair of an English canonical and a Japanese translation.
- Re-align a pair that has drifted (doc-pair-lint failed, or a review found a drift in meaning).

Do NOT use it for:

- Deciding the **content** of a document. The ownership table of ADR-0701 decision 2 owns what is written where, and
  `sync-readme` owns README listings. This skill only carries the language across.
- Changing a decision while translating an ADR. Keep the decisions' numbers, count and meaning 1:1. If you want to change the meaning,
  that is an amendment of the ADR and a stop point (ADR-0001 decision 2).
- Fixing the contents of generated regions (the generator owns them; ADR-0701 decision 4).

## First Step: Confirm Input

Right after starting, confirm two things with `AskUserQuestion`. If the arguments or the preceding message hold candidates, attach them.

1. **Target** — the document path (one file, or a directory; for a directory, list the targets under it and show them).
2. **Direction** —
   - `migrate`: only one Japanese file exists. Move the Japanese to `X.ja.md`, and write the English `X.md`.
   - `sync`: the canonical (English) changed. Bring the translation in line.
   - `sync-from-translation`: only the translation side was edited (the canonical should come first). Carry the edit into the canonical, then tidy the translation.

Until both are settled, do not read or write the target.

## What you may change

- The two files of the confirmed pair (in `migrate`, including the `X.ja.md` that `git mv` creates).
- The migration-in-progress row for that area in the doc-pair declaration (remove it once the area is fully translated).
- Touch nothing else. The owner has approved translating `AGENTS.md` and Accepted ADRs (2026-12-24), but
  an edit that changes meaning is outside that approval.

## Execution Steps

### 1. Read

Read the whole target. For `sync`, read both the canonical and the translation; for `migrate`, the one Japanese file. **The only `.ja.md`
this run may read is the one pair it was pointed at** (the Language section of `AGENTS.md`).

### 2. For migrate, move first

```sh
git mv path/to/X.md path/to/X.ja.md
```

Use `git mv` to keep the Japanese history on the translation side. Then put the note at the top of `X.ja.md`, and remove the frontmatter if there
is any (for a skill or role, the frontmatter is copied to the canonical in the next step).

**First make a commit of only the move and the note** (`git add X.ja.md`, then commit) — if `X.md` is re-created in the same commit,
git records a change to `X.md` and a new `X.ja.md`, and the history cannot be followed as a rename. Skills (`SKILL.md`) and role definitions are
the exception: put the move and the English canonical in the same commit — agents do not load a skill or role that lacks its canonical (for Codex skills and
roles in both environments, `make skill-lint` also fails; it runs in pre-commit too), so a move-only commit cannot exist. In that case, the translation's history cannot be followed
as a rename.

### 3. Write

- `migrate`: write the English `X.md` from `X.ja.md`. For a skill or role, put the frontmatter (`name`, the English
  `description`) in the canonical.
- `sync`: carry the canonical's diff into the translation. Do not rewrite other parts of the translation.
- Keep the heading structure, list nesting, table columns, link targets, code blocks, generated regions and markers as they are.
- Do not translate: identifiers, file paths, commands, code, and what ADR-0701 decision 8 says stays in English.
- Put ADR decision numbers, `ADR-NNNN` references and `<scope>/ADR-NNNN` references at the same places with the same numbers on both sides.
- Write English in concise declarative sentences. One claim per sentence. Add no meaning, drop none, and do not soften it ("〜しない" is "do not"; "〜する" is an imperative or a present-tense assertion; do not soften to "should" or "may want to"). Keep bold emphasis where the original has it.
- Align terms with the translations already used by existing English canonicals (正本 canonical, 訳 translation, 決定 decision, 停止点 stop point, トリップワイヤ
  trip-wire, ユースケース use case, 公開契約 public contract, 生成区間 generated region, 印 marker, 検査 check, 宣言 declaration,
  未配線 not wired, and so on). When unsure, check how English canonicals use a term with `rg -i '<candidate>' -g '*.md' -g '!*.ja.md'`. Report any new term.
- Keep headings short, as noun phrases or imperatives. When the same heading appears in several documents (such as the names of ADR sections), use the same English in every document.
  Refer to AGENTS.md sections by the heading names of its English canonical.
- Links in the translation point to the same targets as the canonical (ADR-0701 decision 7: the translation has the same link targets as the canonical). Do not point only the translation at `Y.ja.md`.
- For the `=` lines of a removal replace region (the lines that come back after removal), keep the marker kind, namespace and order, and translate only the text after `=`.
  It is English in the canonical and Japanese in the translation — copying Japanese text into the canonical brings a Japanese sentence back into the English canonical after removal. Do not write
  a marker's shape (such as `# <namespace>:<word>`) in the text.
- Do not omit the note in any kind of document (README and `docs/**` included).

### 4. Verify

The checks read the files git tracks. `git add` both the canonical and the translation — if the translation is added and the canonical is not,
it fails as an orphan translation; if only the canonical is tracked and the translation is not added, the translation is not checked (outside the grace period, it fails as a missing translation).

```sh
make ai-md-lint MD_GLOBS="<canonical> <translation>"
```

Run it once, at the end, over the files of this pair, and confirm it by its exit code. The checks that read the whole tree are left to CI:
`doc-pair-lint`, `adr-lint` if you touched an ADR, and `skill-lint` if you touched a skill or role
(*Commands to use* in `AGENTS.md` decides whether to run a check locally). Report them as 「CI で確かめる」. For the agreement in meaning of the translated text, which the checks do not examine, read the canonical and the translation side by side, section by section, and report any drift.

### 5. Report

The files paired or synced, the migration-in-progress rows removed, the check results (command and exit code), the checks left to CI, and what the side-by-side reading
fixed and could not fix.

## Checklist

- [ ] Confirmed the target and direction with `AskUserQuestion`.
- [ ] In `migrate`, moved the Japanese to `X.ja.md` with `git mv`, and added the note and other changes with `git add X.ja.md`. Made a commit of only the move and the note
  first (for skill and role definitions, the English canonical is in the same commit).
- [ ] Ran `git add` on both the canonical and the translation.
- [ ] The translation has the note at its top and has no frontmatter.
- [ ] Headings, code blocks, link targets, generated regions and markers are 1:1 (compared by reading). `doc-pair-lint` reported as 「CI で確かめる」.
- [ ] For an ADR, the decision numbers and meaning are unchanged. `adr-lint` reported as 「CI で確かめる」.
- [ ] Read no `.ja.md` outside the pair pointed at. Rewrote no file outside the pair.
