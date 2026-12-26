---
name: canonicalize-doc
description: >-
  Create or align English-canonical Markdown and Japanese translation pairs under ADR-0701. Use when adding or editing a document, migrating a Japanese-only document, or fixing drift on either side of a pair (「訳を作って」「対を合わせて」「英語の正本にして」). Excludes exempt documents, changes to ADR decisions, and decisions about document content. Use sync-readme for README listings.
---

# Canonicalize Doc

Create or align pairs of an English canonical and a Japanese translation. At startup, read
[ADR-0701](../../../docs/adr/0701-documentation-ownership-and-language.md) decisions 6-9.
This skill owns the procedure for aligning pairs, and the reading for meaning that the mechanical checks do not cover.

## Shape of a pair

For the scope of `make doc-pair-lint`, see the doc-pair-lint row in [scripts/README.md](../../../scripts/README.md).

- Place the translation in the same directory as the canonical, as `<name>.ja.md`. Put no link from the canonical to the translation.
- On the first non-empty line of the translation, put a quoted note that contains the canonical's actual file name.

  ```markdown
  > このファイルは `SKILL.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。スキル（役）としては読み込まれません。
  ```

  In a translation of a skill or agent definition, append "スキル（役）としては読み込まれません。" to the end of the note.
- **Put no frontmatter in a translation.** It has been confirmed that Claude Code loads a `.ja.md` with frontmatter in `.claude/agents/` as a role.
  Put the `name` and the English `description` of a skill or role in the canonical's frontmatter.
- Keep 1:1 the sequence of heading levels, the language tag and content bytes of code blocks, the sequence of link targets, the boundaries and contents of generated regions,
  and the checked markers such as `sample:`. Copy the comments inside code blocks as they are, too.
- See `.agents/doc-pair/doc-pair.toml` for exemptions and the grace for untranslated documents. Exempt documents are out of scope.

## When to Use

- When you add a document or edit the canonical, create or align the translation in the same change.
- Migrate a document that has been run as one Japanese file to a pair.
- When a check or review finds a drift in a pair's structure or meaning, align the difference.

## Do NOT

- Do not decide the content of a document. For what is written where, see the ownership table of ADR-0701 decision 2. `$sync-readme` handles README listings.
- Do not change the numbers, count or meaning of ADR decisions. Changing a decision requires the human judgment of ADR-0001 decision 2.
- Do not fix the contents of generated regions. Align the generator's output across the pair (ADR-0701 decision 4).

## First Step: Confirm Input

At startup, confirm the following two points with the user. If the arguments or the preceding message hold candidates, attach them.

1. **Target**. Confirm the file path. If a directory is given, list and show the target paths.
2. **Direction**.
   - `migrate`. Move the one Japanese file to the translation, and write the English canonical.
   - `sync`. Create or update the Japanese translation to match the English canonical.
   - `sync-from-translation`. Carry a change made only in the translation into the canonical, and align the translation to that canonical.

Read or write the target documents only after the target and direction are settled.

## What you may change

Limit edits to the following.

- The two files of the confirmed pair, including the translation that `migrate` moves.
- In `.agents/doc-pair/doc-pair.toml`, the grace row of an area whose migration within the confirmed scope is finished.
- Translating `AGENTS.md` and Accepted ADRs is limited to the scope of the owner's approval of 2026-12-24. An edit that changes meaning requires separate approval.

## Execution Steps

### 1. Read

Read the whole of each existing target. For `migrate`, read the one Japanese file; for `sync` and `sync-from-translation`, read the canonical and the existing translation.
You may read `*.ja.md` only while handling a pair confirmed in this run. When a directory is given, handle it pair by pair as well.

### 2. For migrate, move first

```sh
git mv path/to/X.md path/to/X.ja.md
```

Run `git mv` first, so that the Japanese history continues on the translation side. Next, put the note at the top of the translation, and remove the frontmatter if there is any.
The frontmatter of a skill or role moves to the canonical in the next step.

Before committing, also register the note and frontmatter changes with `git add X.ja.md`. **Normally, first make one commit of only the move and the note.**
If the English canonical is created at the original path in the same commit, Git's normal diff records the original path as changed and the translation path as newly added,
and the translation's history can no longer be followed as a rename.

For skills (`SKILL.md`) and Markdown role definitions, put the move and the English canonical in the same commit.
`make skill-lint`, which runs in pre-commit, fails a state that lacks the canonical. In this case, the translation's history cannot be followed as a rename.

### 3. Write

- `migrate`. Write the English canonical from the moved Japanese. Put the `name` and the English `description` of a skill or role in the canonical.
- `sync`. Carry the canonical's diff into the translation, and keep the other parts of the existing translation. If there is no translation, create it from the whole canonical.
- `sync-from-translation`. Copy what the translation's diff contains into the English canonical first, then align the translation to the canonical.
- In addition to the shape of a pair, keep list nesting and table columns. Keep identifiers, file paths, commands, code, and the terms of ADR-0701 decision 8.
- Put ADR decision numbers and references (ADR-NNNN, `<scope>/ADR-NNNN`) at the same places with the same numbers on both sides.
- Write English in concise declarative sentences. Put one claim in each sentence. Add no meaning, drop none, and do not soften it. Write "〜しない" as "do not",
  and "〜する" as an imperative or a present-tense assertion. Do not soften to "should" or "may want to". Keep bold emphasis where the original has it.
- Align terms with existing English canonicals (正本 canonical, 訳 translation, 決定 decision, 停止点 stop point, トリップワイヤ trip-wire,
  ユースケース use case, 公開契約 public contract, 生成区間 generated region, 印 marker, 検査 check, 宣言 declaration, 未配線 not wired, and so on).
  When unsure, confirm how English canonicals use it with the search below. Report any new term.

  ```sh
  rg -i '<候補>' -g '*.md' -g '!*.ja.md'
  ```

- Make headings short noun phrases or imperatives. When the same heading appears in several documents, use the same English. Refer to `AGENTS.md` sections by the heading names of its English canonical.
- Document links in the translation point to the same targets as the canonical (ADR-0701 decision 7). Do not point only the translation at Y.ja.md.
- For the `=` lines in a removal replace region (the lines that come back after removal), keep the marker kind, namespace and order, and translate only the text after `=`.
  The text is English in the canonical and Japanese in the translation. Copying Japanese text into the canonical leaves a Japanese sentence in the English document after removal.
  Do not write a marker's shape (such as `# <namespace>:<word>`) in the text.
- Do not omit the note in any kind of document. Keep it in README files and documents under docs/ as well.

### 4. Verify

The document-pair check targets the paths Git tracks. `git add` both the canonical and the translation.
If only the translation is tracked, it is judged as having no canonical, even if the canonical file exists in the working tree.
If only the canonical is tracked, an unregistered translation in the working tree is not checked.
If the canonical matches neither an exemption nor the grace for untranslated documents, it is judged as missing a translation.
The structure of a new pair is checked only once both are registered.

```sh
make ai-md-lint MD_GLOBS="<canonical> <translation>"
```

Run Markdown lint once at the end and confirm its exit code. Leave `doc-pair-lint`, `adr-lint` for ADRs, and
`skill-lint` for skills or roles to CI. *Commands to use* in `AGENTS.md` decides whether to run a check locally. Report those gates as 「CI で確かめる」. For meaning, read the canonical and the translation side by side, section by section, and fix drift. Report drift that needs a judgment.

### 5. Report

Report the files paired or aligned, the grace rows removed, the check commands and exit codes, the checks left to CI, and the places the side-by-side reading fixed and the places that remain.

## Checklist

- [ ] Confirmed the target and direction with the user.
- [ ] In `migrate`, moved the Japanese to the translation side with `git mv`, and registered the note and other changes with `git add X.ja.md`.
  Normally committed the move and the note first; for skills and Markdown role definitions, put the English canonical in the same commit.
- [ ] Ran `git add` on both the canonical and the translation.
- [ ] The translation has a note naming the canonical at its top, and has no frontmatter.
- [ ] Headings, code blocks, link targets, generated regions and markers are 1:1, and the narrowed `make ai-md-lint` ran once.
- [ ] Kept the numbers, count and meaning of ADR decisions, where applicable.
- [ ] Reported the applicable whole-tree checks as 「CI で確かめる」.
- [ ] Read only translations of the confirmed pairs, and wrote only files within the permitted scope.
