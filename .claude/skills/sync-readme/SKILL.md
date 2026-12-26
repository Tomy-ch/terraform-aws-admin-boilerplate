---
name: sync-readme
description: >-
  Update one README so its file / directory listing matches what is actually on disk beneath it — missing entries, renamed paths, removed files, outdated one-line descriptions — while respecting nested README boundaries (a subdirectory with its own README gets a one-line digest and a link, never an inlined expansion) and never touching a terraform-docs generated region. Use it when files were added, renamed or removed under a documented directory and its README no longer describes what is there. Operates on exactly one README per invocation. Do NOT use it to write a README's substantive content — responsibility boundary / supported / unsupported / public contract belong to `usecases/<use-case>/README.md` itself (ADR-0102 decision 2, ADR-0701 decision 2) — to judge prose quality, or to reconcile a README's claims with code behavior (the declaration-drift lens of `/impl-review`).
---

# Sync README

Reconcile a README with the files and directories actually present beneath it. Respect nested README
boundaries: when a child directory has its own README, give it a one-line digest and a reference link,
and do not expand its contents.

**This skill fixes "what is there", not "what it guarantees".** The responsibility boundary,
supported / unsupported, and the public contract are owned by `usecases/<use-case>/README.md` itself
([ADR-0102](../../../docs/adr/0102-use-case-centric-scope.md) decision 2,
[ADR-0701](../../../docs/adr/0701-documentation-ownership-and-language.md) decision 2).
A stale listing and a wrong guarantee are separate defects, and this skill does not add guarantee statements.

## When to Use

- A README has drifted from what is beneath it (files added, removed or renamed, descriptions stale).
- You want to update one directory's README without touching nested READMEs.
- You want to list "written but absent" and "present but not written" before deciding what to fix.

**Do not use it to rewrite READMEs across the whole tree recursively.** One invocation handles the scope
of one README only. To sweep a tree, invoke it once per directory.

Do NOT use this skill for:

- Writing a README's **content** (as above, ownership lies with that README and its ADRs).
- Drift between declaration and reality — a guarantee the README states disagreeing with the code's behavior.
  The `declaration-drift` lens of `/impl-review` owns that.
- **terraform-docs generated regions** (`AGENTS.md` *Trip-wires* 4, ADR-0701 decision 4). Editing a generated
  region is a condition to stop work without waiting for a judgment.

## First Step: Confirm Input

**Call `AskUserQuestion` immediately after invocation.**

1. **Path of the target README** — if the arguments or the preceding message contain a path, offer it as a candidate.
2. **Confirm the scope** — the boundary (the directory the README sits in) and the depth limit (default: direct
   children only; a nested directory is represented by the digest of its own README, if it has one).

**Until these are settled, do not read the file tree and do not write anything.**

**Each README is an English canonical with its Japanese translation `README.ja.md` beside it** (ADR-0701 decisions 6-7). Update the canonical first, then bring the translation in line in the same change.

## How the Sync Works

### Scope

- The directory the README sits in is **the scope root**.
- Enumerate the entries directly under the root.
- For each entry:
  - **File**: add it to the listing with a one-line description.
  - **Directory without a README**: add it to the listing; if it is shallow, you may summarize its notable children.
  - **Directory with a README**: add only a one-line digest and a relative link to that README.
    **Do not recurse into it.**

### Detecting drift

Compare the entries the README lists with the actual entries.

- **Listed but not on disk** → remove it (if it carries weight, such as being linked from elsewhere, confirm before removing).
- **Present but not listed** → add it.
- **Looks renamed** (same description, similar path) → fix the path.
- **Stale description** (the role changed) → read the new role from the contents and fix it.

### Things NOT to touch

- **terraform-docs generated regions.** The inside of the markers the generator defines is not a human-written region.
  That region owns the `variable` / `output` listing, so do not copy it into the README prose (ADR-0701 decision 2).
- Hidden files and hidden directories (`.git`, `.DS_Store`, and so on) — unless the README lists them explicitly.
- Anything matched by `.gitignore` (`tmp/`, build artifacts).
- Generated files — `.terraform.lock.hcl`, `docker/images-pin.toml`, `.github/actions-pin.toml`, and the inline
  blocks that `make egress-apply` / `make versions-apply` write.
- The contents of a child directory that has its own README.

## Repo Conventions

- The canonical README is in English, and `README.ja.md` is its Japanese translation (ADR-0701 decisions 6-7). HCL identifiers,
  file names and directory names, and technical terms keep their spelling in both.
- Keep the order and format (table, bullet list, prose) of the existing sections, unless the user explicitly asks for a restructure.
- **Leave prose that is still correct as it is.** Do not rewrite for style. Keep the diff minimal.
- **Do not write change history or background** (ADR-0701 decision 3). "Previously" and "changed to" belong to git.

## What you may change

Following `AGENTS.md` *What you may change*, this skill writes **only the one confirmed README**.
What stays protected during the run: `AGENTS.md` / `CLAUDE.md`, Accepted ADR bodies, `LICENSE`, and generated regions.
Other files under the scope root are **read but not written**.

## Execution Steps

### 1. Read the target README

Read it in full and grasp the following.

- The structure of the existing sections.
- The entries currently listed (files, directories, links).
- Its own conventions (a "directory layout" table, sub-listings).
- **The positions of the generated-region markers** — where the region not written by humans begins.

### 2. Enumerate the actual file tree

Enumerate the entries directly under the scope root. For each one:

- Its name, its kind (file / directory), and, for a directory, whether it has its own README.
- For a file, read only enough to know its role (the package comment, the first few lines, the `description` of a `variable`).
- For a directory with its own README, read only the first paragraph of that README to get a digest.
- For a directory without a README, you may name its notable children (do not recurse deeply).

### 3. Compute the diff

Build three lists.

- **To add**: on disk, and absent from or stale in the README.
- **To remove**: in the README, not on disk.
- **To fix**: in both, but with a different description or path.

**If an entry to remove is referenced from elsewhere, present it to the user before removing it.**

### 4. Apply the update

Rewrite the README to match reality.

- Put new entries into the appropriate section, in the existing format.
- Remove stale entries.
- Fix descriptions and paths.
- Write a child directory that has its own README as a one-line digest plus a relative link
  (`- [sub/](sub/README.md) —— 短い要約`).
- Keep unrelated sections (introduction, badges, license) **verbatim**.
- **Do not touch generated regions.**

### 5. Verify

- Confirm that every entry in the updated README points to a file or directory that exists.
- Confirm that no existing entry, apart from ignored ones, is missing.
- Confirm that no nested README has been expanded.
- Confirm that generated regions are unchanged (check with `git diff`).

### 6. Verify with Markdown Lint

```sh
make ai-md-fix MD_GLOBS=<target README>
make ai-md-lint MD_GLOBS=<target README>
```

`make md-fix` applies `markdownlint-cli2 --fix`, and `make md-lint` checks the result against `.markdownlint-cli2.yaml`. Without
`MD_GLOBS` both act on the whole repository, and `md-fix` can rewrite unrelated Markdown. Run them once, at the end, and fix what
remains by hand (heading hierarchy, duplicate headings, bare URLs). CI checks the whole repository, so do not loop here: report
what you fixed after the run as 「CI で確かめる」 (*Commands to use* in `AGENTS.md` decides whether to run a check locally).

### 7. Report

Report the entries you added / removed / fixed, and the files you wrote.

## Checklist

- [ ] Confirmed the path of the target README with `AskUserQuestion`.
- [ ] Confirmed the scope root and the depth limit.
- [ ] Computed the drift (the three lists: add / remove / fix).
- [ ] Brought the README in line with reality while keeping its structure.
- [ ] Each child directory with its own README is a one-line digest plus a link (not expanded).
- [ ] **Did not touch terraform-docs generated regions** (checked with `git diff`).
- [ ] Confirmed that removed entries are not referenced from elsewhere.
- [ ] Ran `make ai-md-lint` once on the target README, fixed what it reported, and reported the rest as 「CI で確かめる」.
- [ ] Did not rewrite any file other than the target README.

## Notes

- Do not rewrite nested READMEs recursively. One invocation handles the scope of one README.
- Do not remove listed entries unconditionally.
- Do not restructure a section that is still correct just for its format.
- For a README with no convention to follow yet (newly created, no structure), ask whether to use a table, a bullet list or prose.
- When a README intentionally lists items outside its directory (such as the repository-root README listing the whole
  repository), confirm the scope before treating that as drift.
