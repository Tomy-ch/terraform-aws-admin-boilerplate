---
name: commit
description: >-
  Analyze the current working-tree changes (staged + unstaged), group them into appropriately-scoped commits with the project's prefix convention (Feat / Fix / Refactor / Perf / Docs / Test / Build / CI / Chore / Style / Revert), and execute each commit in Japanese after user approval. Use it whenever changes are ready to be committed — 「コミットして」「変更をまとめて」. Respects `CLAUDE.md`'s git rules, and warns when the current branch's PR is already merged so a fresh branch is cut first. Do NOT use it to push or open a PR (`submit-pr`).
argument-hint: '[--dry-run] [--scope=staged|all]'
allowed-tools: Bash(git status:*), Bash(git diff:*), Bash(git log:*), Bash(git add:*), Bash(git commit:*), Bash(git branch:*), Bash(git rev-parse:*), Bash(git reset:*), Bash(git fetch:*), Bash(git switch:*), Bash(gh pr view:*), Bash(make ai-go-fmt:*), Bash(make base-branch:*), Read, AskUserQuestion
---

# Commit

You have been invoked via `/commit`. Argument string: `$ARGUMENTS`

This command analyzes uncommitted changes in the working tree and produces one or more git commits with appropriate granularity and the project's prefix convention. All commit messages are in Japanese, per `CLAUDE.md`.

This command runs no checks. CI runs them. *Commands to use* in `AGENTS.md` decides whether to run a check locally.

The only check that `git commit` starts is the message check (`commit-msg` in `.lefthook.yaml`). The hook starts its tool in a container by default. In a window that runs tools on the host, prefix the command: `RUNNER_MODE=host git commit`.

## Step 0. Auto-format

Run `make ai-go-fmt` once at the very start to absorb formatting fixes. This removes the most common source of noise from the subsequent diff inspection.

```sh
make ai-go-fmt
```

`make go-fmt` formats only the Go under `scripts/`. Markdown formatting belongs to `make md-fix`,
but that target acts on the whole repository, so Step 0 does not run it — it would sweep in files unrelated to this change.

If `make ai-go-fmt` fails, abort and report the failure to the user. Do not continue. Any changes it produces are folded into the working tree and become part of the candidate change set inspected in Step 2.

## Step 1. Pre-flight Checks

Run these in parallel:

```sh
git rev-parse --abbrev-ref HEAD                      # current branch
git rev-parse HEAD                                   # current HEAD commit (save as ORIGINAL_HEAD)
git status --porcelain                               # staged + unstaged
git diff --shortstat                                 # unstaged summary
git diff --staged --shortstat                        # staged summary
git rev-parse --verify MERGE_HEAD 2>/dev/null        # detect ongoing merge
git rev-parse --verify CHERRY_PICK_HEAD 2>/dev/null  # detect ongoing cherry-pick
git rev-parse --verify REBASE_HEAD 2>/dev/null       # detect ongoing rebase
```

**Do not copy the protected-branch patterns** (ADR-0603 decisions 1-3, `AGENTS.md` *Git conventions*). The single declaration is
`.github/settings/branches.json`. The include of the common ruleset (`.github/settings/rulesets/common.json`) is
generated from it, and `make repo-settings-check` verifies that it matches the full set of protected targets. Read the generated side, so you do not reassemble the globs:

```sh
git rev-parse --abbrev-ref HEAD
jq -r '.conditions.ref_name.include[]' .github/settings/rulesets/common.json
```

The current branch is a protected branch when it matches any entry in that list (strip `refs/heads/` and read `**/*`
as a glob).

Save the current HEAD commit hash as `ORIGINAL_HEAD`. This is the rollback target if anything fails during Step 5.

Bail out (do not commit) if any of the following:

- Current branch is a **protected branch** (determined as described above). Per `AGENTS.md` git rules, never commit to protected branches. Inform the user and ask them to create a feature branch first (e.g., `feature/<issue-or-topic>`).
- Both staged and unstaged porcelain outputs are empty. Tell the user there is nothing to commit and stop.
- Any of `MERGE_HEAD` / `CHERRY_PICK_HEAD` / `REBASE_HEAD` is set. The repository is mid-operation; ask the user to resolve that first.

### Merged-PR check (recommend a fresh branch when the current branch's PR is already merged)

After the branch passes the protected-branch bail-out, check whether the current branch already has an associated pull request that has been **merged**. Adding new commits onto a branch whose PR is already merged is almost always unintended — the commits would pile up on a dead branch that no longer flows into its base, and a later `submit-pr` would try to reopen / update a merged PR.

Run (gh CLI; degrade gracefully when `gh` is missing, unauthenticated, or there is no remote — in that case skip this check and continue):

```sh
gh pr view --json number,state,mergedAt,baseRefName,headRefName,url 2>/dev/null
```

Interpret the result:

- **No PR found, or `gh` unavailable** → continue normally (no action).
- **`state` is `OPEN`** → normal "existing PR branch" case. Continue; Step 6 already enforces the ask-before-push rule for PR branches.
- **`state` is `MERGED`** (or `mergedAt` is non-null) → STOP before committing and use `AskUserQuestion` to recommend cutting a new branch from the (latest) base:
  - Question: 「現在のブランチ `<headRefName>` は PR #`<number>` が既にマージ済みです。このままコミットすると、base に流れない死んだブランチに積み増しになります。新しいブランチを切って作業しますか？」
  - Options:
    - 「新しいブランチを切る（推奨）」 — propose a branch name derived from the pending change (e.g. `feature/<topic>`), confirm it, then refresh the base and switch:

      ```sh
      BASE=$(make -s base-branch)
      test -n "$BASE" || { echo "ベースブランチを解決できませんでした"; exit 1; }
      git fetch origin "$BASE"
      git switch -c <new-branch> "origin/$BASE"
      ```

      The base here is the **current** active release line, which `make base-branch` resolves from `origin`'s live state — not the merged PR's `baseRefName`. That field records the line the old work merged into, and a release line may well have opened since; branching off it would start the new work one generation behind. This is also why `gh repo view --json defaultBranchRef` is not the answer: the GitHub default branch lags behind the active line too. Note that `git switch -c … origin/release/*` sets the new branch's upstream to the **protected** base, so the eventual push must use an explicit refspec (`git push -u origin <new-branch>`), never a bare `git push` (which would target the protected base). The uncommitted working-tree changes carry over to the new branch; continue the normal flow (Step 2 onward) on it. **Exception:** under `--dry-run`, do not switch branches — only surface the warning and the recommended command, then proceed with the dry-run proposal.
    - 「このブランチのまま続ける」 — the user accepts committing on the merged branch; continue on the current branch.
- **`state` is `CLOSED`** (closed without merge) → not blocked, but note it to the user once (the branch's PR was closed) and continue.

Parse `$ARGUMENTS`:

| Flag | Effect |
| --- | --- |
| `--dry-run` | Produce the grouping proposal but do not stage or commit. |
| `--scope=staged` | Only consider currently-staged changes. |
| `--scope=all` | Consider both staged and unstaged (default). |

## Step 2. Inspect Changes

Collect detailed diffs to understand the nature of each change:

```sh
git diff --staged                     # full staged diff
git diff                              # full unstaged diff
git diff --staged --name-only
git diff --name-only
```

Treat the following as **rider files** — they never form their own commit, but ride along with the source change that produced them:

- Generated regions and generated declarations: the terraform-docs region of `README.md`, `.terraform.lock.hcl`,
  `docker/images-pin.toml`, `.github/actions-pin.toml`, and the inline blocks that `make egress-apply` /
  `make versions-apply` write

Example: a `.github/egress.toml` change brings the regenerated bullfrog `with:` blocks with it in the same commit. A `mise.toml` version bump brings the `FROM` of `docker/tools/Dockerfile` and the `go` directive of `scripts/go.mod` (the output of `make versions-apply`) in the same commit.

## Step 3. Prefix Reference

Use exactly **one** of the following prefixes per commit (capitalized, English, colon-suffixed):

| Prefix | Purpose | Examples |
| --- | --- | --- |
| `Feat:` | New capability | A new use case under `usecases/`, a new gate, a new operations tool under `scripts/` |
| `Fix:` | Bug fix (correcting behavior that deviates from intent) | Error-handling fix, logic correction |
| `Refactor:` | Internal cleanup without changing external behavior | Function split, rename, responsibility move, layer reorganization |
| `Perf:` | Performance improvement | Query optimization, N+1 elimination, allocation reduction |
| `Docs:` | Documentation change | `README*`, `docs/`, ADR, code comments, release notes |
| `Test:` | Adding or fixing tests | `*_test.go`, test fixtures, test helpers |
| `Build:` | Build system, dependencies, tooling | `Dockerfile`, `scripts/go.mod` / `go.sum`, `Makefile`, `.makefiles/**`, `mise.toml` |
| `CI:` | CI/CD configuration | `.github/workflows/**`, `.lefthook.yaml`, GitHub Actions related |
| `Chore:` | Miscellaneous chores | `.gitignore`, editor settings, `.claude/**`, other small tasks |
| `Style:` | Formatting-only changes that do not affect logic | Output of `make go-fmt` / `make md-fix` |
| `Revert:` | Undoing an existing commit | Output of `git revert`, or an equivalent manual revert |

Do not invent prefixes outside this list. When ambiguous, choose the closest match (most cases are one of `Feat` / `Fix` / `Refactor`).

### Path-based hints

| Path pattern | Candidate prefix |
| --- | --- |
| `usecases/**/*.tf`, `modules/**/*.tf`, `env/**/*.tf` | `Feat` / `Fix` / `Refactor` (judge from the diff) |
| `scripts/**/*.go` (non-test) | `Feat` / `Fix` / `Refactor` / `Perf` (judge from the diff) |
| `**/*_test.go`, `**/*.tftest.hcl` | `Test` |
| `docs/adr/**` | `Docs`; `Refactor` when only the numbers move |
| `usecases/<use-case>/README.md`, `docs/**/*.md`, `README*.md`, `AGENTS.md` | `Docs` |
| `Dockerfile`, `docker/**`, `scripts/go.mod`, `scripts/go.sum`, `Makefile`, `.makefiles/**`, `mise.toml` | `Build` |
| `.github/workflows/**`, `.github/actions/**`, `.lefthook.yaml`, `.github/egress.toml` | `CI` |
| `.gitignore`, `.claude/**`, editor settings | `Chore` |

## Step 4. Propose Grouping

Build a list of proposed commits with appropriate granularity. Each item:

```txt
[N] <Prefix>: <short Japanese title>
    files:
      - path/to/file1
      - path/to/file2
    rationale: <why these belong in one commit>
```

### Granularity guidance

- **One semantic change = one commit.** Do not mix feature + refactor + fix into a single commit.
- **Tests may co-locate with the implementation they cover** (a new handler and its tests belong together). If you are only adding tests for existing code, that goes into a standalone `Test:` commit.
- **Generated artifacts co-locate with their source change.** The output of `make egress-apply` /
  `make versions-apply` / `make pin-actions-apply` / `make pin-images-apply` belongs in the same
  commit as the declaration that produced it — a declaration committed without its generated blocks
  leaves the check red on the very next commit.
- **A renumbering of `docs/adr/**` is one commit with every reference it touches** (ADR-0001 decision 7).
  Split it, and the tree carries broken references for as long as the split lasts.
- **Formatting-only changes are standalone `Style:` commits.** Output produced by Step 0's `make go-fmt` may be folded into the appropriate existing group when it is clearly part of the same change; if it is unrelated, surface it as a separate `Style:` commit.
- **`Docs:` is standalone by default.** Exception: when documentation is part of a new feature (e.g., a README added alongside a new package), they may co-locate.
- **One prefix per commit.** If you feel the urge to write two, the grouping is wrong.

### Confirmation

Confirm the proposal via `AskUserQuestion`:

- Question: 「提案したコミット分割でよいですか？」
- Options: 「この提案で進める」 / 「修正したい箇所を指摘する」

When `--dry-run` is set, print the proposal and stop. Do not stage or commit.

## Step 5. Execute Each Commit

For each approved group, run the following in order:

```sh
# Stage only the files belonging to this group (never use -A / .)
git add path/to/file1 path/to/file2

# HEREDOC is required (preserves the title / blank line / body / footer layout).
git commit -m "$(cat <<'EOF'
<Prefix>: <short Japanese title>

<Optional body: what changed and why>

Co-Authored-By: Claude {running model} <noreply@anthropic.com>
EOF
)"
```

### Commit message rules

- **Title**: `<Prefix>: <Japanese title>`, aim for 50 characters or fewer.
- **Body**: Optional. If present, leave one blank line after the title and wrap around 72 characters. Prefer "why" over "what".
- **Language**: Japanese (per the output rule in `CLAUDE.md`).
- **`Co-Authored-By` footer**: Required. `Claude <model> <noreply@anthropic.com>`, where `<model>` is the identity of the model actually executing the commit, as the harness states it (e.g. `Opus 5 (1M context)`) — never guessed. Do not write a version number into this file: it would be the same fact in two places, and the copy nobody re-reads is the one that goes stale.
- **`Refs:` footer (review-applied commits only)**: when a commit applies a finding from `/impl-review` or `/test-review`, say which finding in the body. Omit it for ordinary commits.
- **HEREDOC**: Required (keeps the title + blank line + body + footer layout intact).
- **Never use `-a`, `git add -A`, or `git add .`.** Always stage files by name (avoids sweeping in `.env` or credentials).
- **`--no-gpg-sign` and `--amend` remain prohibited** (`--amend` is also hard-blocked by `permissions.deny`). To revise the last commit, `git reset` (mixed — never `--hard`) to unstage everything, then re-`git add` the intended files and recommit; a bare `git reset --soft` can leave stale index entries, so prefer the mixed reset + explicit re-add.

### Error handling

If the message check rejects the message, no commit is created. Fix the message and run the same `git commit` again. Do not bypass the check with `--no-verify`.

If `git add` or `git commit` fails for any group for another reason (file-path typo, mid-operation state that slipped through pre-flight, GPG signing failure, etc.):

1. Stop further commits immediately. Do not continue with the next group.
2. Report to the user:
   - Which group failed (`[k]` index and proposed title)
   - The captured stderr from the failed command
   - The commits already created in this session: `git log --oneline <ORIGINAL_HEAD>..HEAD`
3. Use `AskUserQuestion` to ask how to recover:
   - Question: 「ここまでに作成したコミットをどうしますか？」
   - Options:
     - 「ロールバックする (`git reset --mixed <ORIGINAL_HEAD>`)」 — rewinds HEAD to the saved `ORIGINAL_HEAD`, leaves all changes in the working tree, clears the index
     - 「そのまま残して停止する」 — keep the partial commits and hand control back to the user
4. If the user chooses rollback, run `git reset --mixed <ORIGINAL_HEAD>` and confirm with `git status` and `git log --oneline -n 3`. Never use `--hard`.

## Step 6. Push Policy and Final Reminder

- **Do not auto-push** (per `CLAUDE.md` git rules).
- Report the number of commits and their list (`git log --oneline <ORIGINAL_HEAD>..HEAD`):

  ```txt
  N 件のコミットを作成しました。
  <git log --oneline の出力>
  プッシュは手動で実行してください: `git push`
  ```

- When working on an existing PR branch, follow `CLAUDE.md` and ask before pushing:
  「変更はローカルにコミット済みです。これらの変更をプルリクエストにプッシュしますか？」

## Constraints (Summary)

- ❌ Direct commits to a protected branch (the list held by the include of `.github/settings/rulesets/common.json`)
- ❌ Auto-running `git push` / `git push --force` / `git reset --hard` / `git checkout --` / `git clean -f`
- ❌ `--no-gpg-sign` / `--amend`
- ❌ `git add -A` / `git add .` / `git commit -a` (always name files explicitly)
- ❌ Mixing multiple prefixes in one commit
- ❌ `--no-verify`
- ✅ Japanese commit messages
- ✅ HEREDOC for the message
- ✅ `Co-Authored-By` footer
- ✅ Stage only the files in the current group
- ✅ `make ai-go-fmt` once at Step 0 before inspection
- ✅ Capture `ORIGINAL_HEAD` at Step 1 for safe rollback
- ✅ At Step 1, detect a current branch whose PR is already merged (`gh pr view`) and recommend cutting a fresh branch from the base before committing (degrade gracefully when `gh` is unavailable)
- ✅ On failure, propose `git reset --mixed <ORIGINAL_HEAD>` via `AskUserQuestion`

## Checklist

Before reporting completion, confirm:

- [ ] `make ai-go-fmt` ran successfully at Step 0
- [ ] `ORIGINAL_HEAD` captured before any commit
- [ ] Commits were made on a non-protected branch
- [ ] Checked whether the current branch's PR is already merged; if so, recommended cutting a fresh branch (and acted on the user's choice)
- [ ] Repository was not mid-merge / mid-rebase / mid-cherry-pick
- [ ] The user approved the proposed grouping (unless `--dry-run`)
- [ ] Each commit has a single prefix
- [ ] Each commit message is in Japanese and includes the `Co-Authored-By` footer
- [ ] Each commit message was passed via HEREDOC, and no commit used `--no-verify`
- [ ] `git add` named files explicitly (no `-A` / `.`)
- [ ] Generated artifacts co-located with their source change
- [ ] The number of commits and their list were reported to the user
- [ ] No automatic push was performed
