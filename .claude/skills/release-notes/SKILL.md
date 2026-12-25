---
name: release-notes
description: >-
  Generate a Japanese release note Markdown file under `.github/release/` summarizing changes between a specified `origin` git tag (or `production` for the first release) and `HEAD`, in the project's canonical sectioned format with a list of the issues closed as completed. Both the FROM tag and the new release version are confirmed with the user. Triggers: 「リリースノートを作成」, "release notes", 「v1.x.y のリリースノート」.
---

# Release Notes Generation Procedure

This skill defines the work procedure for generating a Japanese release note that summarizes the changes between a specified `origin` git tag and the current `HEAD`, and writes it to `.github/release/<NEW_VERSION>.md`.

**This file is a contract, not a description.** When `scripts/release/release` creates a tag, it reads the file as
the tag body with `git tag -a <v> -F .github/release/<v>.md`, and also makes it the GitHub Release body with
`gh release create --notes-file` (`notePath` / `tagSteps` in `scripts/release/release/main.go`).
**Without it, the tag cannot be created.**

The existing notes in `.github/release/` are the model for shape and style. If there are none, this run's note becomes the model from then on.

## First Step: Confirm the FROM Tag and the New Version

This skill **MUST call `AskUserQuestion` immediately after invocation** to confirm two values, in the following order. Do NOT silently adopt a value from skill arguments or recent messages — an explicit confirmation is required to prevent misconfiguration.

### 1. FROM tag (comparison base)

1. Run `git fetch --tags --prune origin` to ensure local tag refs are up to date.
2. Collect the most recent SemVer tags from `origin`:

    ```sh
    git ls-remote --tags origin | awk -F/ '{print $NF}' | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | sort -V | tail -5
    ```

3. Invoke `AskUserQuestion`:
    - Question: "比較元 (FROM) の origin タグを指定してください。"
    - Provide the top 3 most recent tags as options, plus an "Other" fallback for older tags.
4. Validate that the answer matches `^v[0-9]+\.[0-9]+\.[0-9]+$` and that `git rev-parse <FROM>^{commit}` succeeds. Use it as `<FROM_TAG>`.

**When there is no tag at all (the first release)**, offer `origin/production` as the comparison-base candidate
instead of steps 3-4 above. Tags are created at the tip of `production` (`tagSteps` in `scripts/release/release`), so
the tip of a `production` that has never been released stands for "the previous release". Read the chosen ref as
`<FROM_TAG>` in what follows, and write 「初回のリリースで、比較元は `production` の `<短い SHA>`」 in the
`概要` section. `<NEW_VERSION>` cannot be computed by incrementing an existing tag, so recommend the candidate derived
from the branch. How to create the first tag is owned by the release row of `scripts/README.md`.

### 2. New version (NEW_VERSION)

1. Offer patch / minor / major candidates derived from `<FROM_TAG>` (a simple increment is enough. This repository
   has no CLI that only computes the version. `scripts/release/release` holds the computation **through tag creation**
   as one unit, and calling it here enters a procedure that cannot be undone).
2. Also take a candidate from the current branch (`git rev-parse --abbrev-ref HEAD`).
   If it matches `release/vX.Y.Z`, **that version is very likely the target of this note**, because
   the name of a release line and the tag created on it point at the same version.
3. Invoke `AskUserQuestion`:
    - Question: "新しいリリースのバージョン (NEW_VERSION) を指定してください。"
    - Options: the patch / minor / major candidates and the branch-derived candidate.
4. Validate the answer matches `^v[0-9]+\.[0-9]+\.[0-9]+$`. Use it as `<NEW_VERSION>`.

Do NOT read git history, run diffs, or write any file until both values are confirmed.

## Preconditions

- `<FROM_TAG>` exists on `origin` and is reachable from `HEAD`.
- The working tree may be dirty, but only changes that are committed (i.e., between `<FROM_TAG>` and `HEAD`) will appear in the release notes. If `git status --porcelain` is non-empty, mention this to the user once before writing.
- Do NOT work directly on a protected branch when committing the generated file (see *Git conventions* in AGENTS.md). The protected set is `conditions.ref_name.include` in `.github/settings/rulesets/common.json`, generated from `.github/settings/branches.json`. Use the current branch as-is for *reading* git state, but instruct the user to commit on an appropriate feature branch if they are currently on a protected branch.

## What you may change

Invoking this skill counts as an instruction to edit `.github/` (`AGENTS.md` *Instruction by invoking a skill*). **Only the following may be created.**

- `.github/release/<NEW_VERSION>.md` (new file only)

The following remain protected even during skill execution:

- `AGENTS.md` / `CLAUDE.md`
- Existing release notes under `.github/release/` (this skill never modifies or overwrites an existing file — if `.github/release/<NEW_VERSION>.md` already exists, stop and ask the user)
- Generated content — terraform-docs generated regions, `.terraform.lock.hcl`, and the inline blocks that `make *-apply` writes
- Everything outside `.github/release/`

## Execution Steps

Once `<FROM_TAG>` and `<NEW_VERSION>` are confirmed, execute the following.

### 1. Guard: Output File Does Not Exist

```sh
test ! -e .github/release/<NEW_VERSION>.md
```

If the file already exists, stop and ask the user how to proceed (do not overwrite silently).

### 2. Collect Diff Metadata

Gather the following from `<FROM_TAG>..HEAD`:

```sh
# Commit count
git rev-list --count <FROM_TAG>..HEAD

# File change count and +/- lines (diffstat summary)
git diff --shortstat <FROM_TAG>..HEAD

# Commit log with subjects (non-merge first, then merges for context)
git log --no-merges --pretty=format:'%h %s' <FROM_TAG>..HEAD
git log --merges     --pretty=format:'%h %s' <FROM_TAG>..HEAD

# Changed files grouped by top-level directory (for scope inference)
git diff --name-only <FROM_TAG>..HEAD | awk -F/ '{print $1}' | sort -u
```

Optionally, for richer context on individual commits:

```sh
git log --no-merges --pretty=format:'%h%n%s%n%b%n---' <FROM_TAG>..HEAD
```

Collect the issues closed as completed (used for the `対応した issue` section). The range is the issues closed after
the date of the `<FROM_TAG>` commit; for the first release, it is every closed issue. Do not include issues closed as
`not planned`.

```sh
export SINCE=$(git log -1 --format=%ct <FROM_TAG>)
gh issue list --state closed --limit 500 --json number,title,stateReason,closedAt,labels \
  --jq '.[] | select(.stateReason=="COMPLETED" and (.closedAt|fromdateiso8601) > (env.SINCE|tonumber))
        | "\(.number)\t\([.labels[].name]|join(","))\t\(.title)"'
```

Exclude report issues that CI or similar files on a schedule (for example, Tool Version Report), because they are not
work that was done, and state the exclusion at the start of the section.

### 3. Categorize Commits

Inspect each non-merge commit subject and bucket it. Match both English and Japanese-style prefixes used in this repo (`Feat:`, `Fix:`, `Refactor:`, `Docs:`, `Chore:`, `Test:`, etc.):

| Bucket | Section in the output |
| --- | --- |
| Feat / Feature | `### 新機能・改善` |
| Refactor / Perf / Chore (impl-affecting) | `### 新機能・改善` (as sub-bullet) |
| Fix / Bugfix | `## 不具合修正` |
| Docs | `### 新機能・改善` → `#### ドキュメント整備` |
| Test / CI / Build | `### 新機能・改善` → `#### 開発ツールチェーンの同期` or `#### その他の改善` |

When the bucket is ambiguous, inspect the changed file paths from step 2 to infer scope:

| Place touched | What it means to the reader |
| --- | --- |
| `usecases/` / `modules/` / `env/` | A public contract change. **It affects users the most** |
| `docs/adr/` | A decision added or changed (the form is ADR-0001 decision 2). **The norms changed** |
| `scripts/` / `.makefiles/` | Operations mechanisms. Checks added or removed show up here |
| `.github/workflows/` / `.github/settings/` | CI and protection settings. State it explicitly if required checks were added or removed |
| `docker/` / `mise.toml` | The execution environment and tool versions |
| `.claude/` | Agent configuration. It does not affect users' operations |

### 4. Compose the Release Note

Write `.github/release/<NEW_VERSION>.md` in **Japanese**. The required top-level structure is:

```markdown
<!-- markdownlint-disable MD041 -->
## 概要

{2–4 行で、このリリースの趣旨を要約する。FROM_TAG → NEW_VERSION の位置づけ（パッチ/マイナー/メジャー）に触れる。}

変更規模は以下です。

- `<N>` コミット
- `<M>` ファイル変更
- `+<INS> / -<DEL>`

## 変更内容

### 新機能・改善

#### {サブカテゴリ（例: ランタイム・ライブラリのアップデート / 開発ツールチェーンの同期 / ドキュメント整備 / その他の改善）}

- {変更内容を、コミットの羅列ではなく「読んで理解できる粒度」でまとめる}
  - {参照すべきコミット hash や PR があれば付記}

## 対応した issue

{このリリースまでに完了として閉じた issue です（除いたものがあれば、ここで名指す）。}

### {主題（例: フェーズとユースケース / 判断 / 検査とゲート / 開発中に見つけて直した不具合）}

- #{番号} {issue の題を、読める日本語に整えたもの}

## 動作確認手順

1. {このリリースで変わった箇所を確認するための具体手順}
2. ...

## 影響（想定されるメリット／注意点）

- ✅ {メリット}
- ⚠️ {注意点（破壊的変更・運用変更・依存更新の影響など）}

## 追加ライブラリ

- {追加された依存。無ければ「なし（既存依存のバージョン更新のみ）」}

## 不具合修正

- {Fix 系コミットを文章化したもの}

## 補足・備考

- {公開契約の破壊的変更の有無、必須検査の増減、ADR の決定の変更、未配線のまま残っているもの}
```

Rules for the content:

- **Do not paste raw commit subjects.** Summarize them in human-readable Japanese sentences.
- **Group by theme**, not by chronology.
- **Reference concrete file paths or component names** when they help readers locate the change (for example, `scripts/toolchain/versions/`, `.github/settings/checks.json`).
- **Be honest about scope.** If a section has no content (e.g., no bug fixes), write `- 該当なし` rather than fabricating items.
- **If existing notes exist, match their style.** If none exist, this run becomes the model.
- **Keep the body to about 100 lines. The `対応した issue` section does not count toward this.** This keeps the
  length at which a reader can take in the whole release at once; the issue list is a reference store that grows in
  proportion to the number of issues. If it goes over, raise the granularity by merging themes rather than adding
  sections. How to count:

  ```sh
  awk '/^## 対応した issue/{skip=1;next} /^## /{skip=0} !skip' .github/release/<NEW_VERSION>.md | wc -l
  ```

- **Write the `対応した issue` list as one line per issue**, and add no explanation. The body's sections carry the
  explanation. Split it by headings per theme, aligned with how the body's sections are split.
- **`不具合修正` covers fixes to an already released version.** Bugs found and fixed during development before the
  release go in `対応した issue`, and `不具合修正` points there.

### 5. Show a Preview Before Writing

Before calling `Write`, present the proposed content to the user (either inline or via a short summary plus the file path), and confirm with one final `AskUserQuestion`:

- Question: "この内容で `.github/release/<NEW_VERSION>.md` に書き出してよいですか？"
- Options: "書き出す" / "修正したい箇所を指摘する"

Only proceed with `Write` after the user confirms.

### 6. Verify with Markdown Lint

After writing, run:

```sh
make ai-md-fix
make ai-md-lint
```

`make md-fix` runs `markdownlint-cli2 --fix` on the entire repository to auto-fix common issues (blank-line placement around headings / lists / code blocks, trailing whitespace, file-final newline, etc.). `make md-lint` then verifies that the result is clean against `.markdownlint-cli2.yaml`.

If `make ai-md-lint` reports remaining errors:

1. Read the lint output.
2. Fix the violations manually (rules that auto-fix cannot resolve, e.g., heading hierarchy, duplicate headings, bare URLs).
3. Re-run `make ai-md-fix` then `make ai-md-lint` until clean.

Do NOT report the skill as complete until `make ai-md-lint` exits cleanly.

`make md-fix` operates on the entire repository, so it may modify Markdown files unrelated to this release note. List any such files when reporting completion so the user can review the broader change set.

### 7. Final Verification

After writing and lint:

- Confirm the file exists at `.github/release/<NEW_VERSION>.md`.
- Do NOT stage, commit, or push the file. Inform the user that the file has been created and let them handle git operations per AGENTS.md rules.

## Checklist

Confirm the following before reporting completion:

- [ ] `<FROM_TAG>` confirmed with the user via `AskUserQuestion` and verified to exist on `origin`
- [ ] `<NEW_VERSION>` confirmed with the user via `AskUserQuestion` and validated against SemVer
- [ ] `.github/release/<NEW_VERSION>.md` does not already exist
- [ ] Diff metadata (commit count / file count / +/- lines) collected from `git`
- [ ] Commits categorized into the sections above
- [ ] Release note drafted in Japanese, matching the canonical format
- [ ] The body excluding `対応した issue` is about 100 lines (report the line count from the `awk` above)
- [ ] Issues closed as completed collected, and the excluded ones (scheduled reports and the like) stated at the start of the section
- [ ] Preview confirmed by the user
- [ ] `.github/release/<NEW_VERSION>.md` written
- [ ] `make ai-md-lint` exits cleanly
- [ ] User informed that no git operations were performed

## Notes

- Output language inside the file MUST be Japanese (per `CLAUDE.md` language rules), regardless of the language used during interaction with the user.
- This skill never amends, force-pushes, tags, or pushes. Git operations remain the user's responsibility.
