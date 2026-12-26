---
name: submit-pr
description: >-
  Push the current feature branch to `origin` and create or update its GitHub pull request, filling the body from `.github/pull_request_template.md` in Japanese and asking before any push. Its first action is to offer a pre-push `/impl-review` and `/test-review`; choosing either cancels submit-pr, since the fixes they produce must be committed first. It asks again after the PR exists, because that is when `/impl-review` can post its findings inline. Use it whenever the branch is ready to go up — 「PR 作って」「プルリクにして」. Do NOT use it to commit the working tree first (`commit`) or to merge the PR.
---

# Submit PR

This skill pushes the current branch to `origin` and ensures a GitHub pull request exists for it. It handles two cases automatically:

- **Create**: no PR exists for the current branch → push (with `-u` if no upstream) and open a new PR.
- **Update**: an open PR already exists → confirm with the user, then push (the PR's diff auto-updates).

The PR body is filled from `.github/pull_request_template.md`. The skill never auto-pushes, never overwrites an existing PR's title/body, and never force-pushes.

## Preconditions

- `gh` CLI is installed and authenticated (`gh auth status` succeeds).
- Current branch is not a protected branch (determined in Step 0).
- Working tree is clean. If there are uncommitted changes, the skill aborts and suggests running `/commit` first.

## Step 0. Pre-flight Checks

Run in parallel:

```sh
git rev-parse --abbrev-ref HEAD                          # current branch
git status --porcelain                                   # working-tree state
git rev-parse --verify '@{u}' 2>/dev/null                # upstream existence
git log '@{u}'..HEAD --oneline 2>/dev/null               # unpushed commits (if upstream)
gh auth status
```

Bail out if any of the following:

- Branch is a protected branch → tell the user to switch to a feature branch.
- `git status --porcelain` is non-empty → tell the user to run `/commit` (or stash) first.
- `gh auth status` fails → tell the user to run `gh auth login`.

**Do not copy the protected-branch patterns** (ADR-0603 decisions 1-3, `AGENTS.md` *Git conventions*). The single declaration is
`.github/settings/branches.json`. The include of the common ruleset (`.github/settings/rulesets/common.json`) is
generated from it, and `make repo-settings-check` verifies that it matches the full set of protected targets. Read the generated side, so you do not reassemble the globs:

```sh
git rev-parse --abbrev-ref HEAD
jq -r '.conditions.ref_name.include[]' .github/settings/rulesets/common.json
```

The current branch is a protected branch when it matches any entry in that list (strip `refs/heads/` and read `**/*`
as a glob).

The four valid working states going into Step 2:

| Upstream | Unpushed commits | Meaning |
| --- | --- | --- |
| none | n/a | First push case |
| set | > 0 | Subsequent push case |
| set | 0 | Nothing to push; PR may still need to be created |
| set | 0 + PR open | Nothing to do (handled in Step 2) |

### Step 1. Pre-push Local Review Gate (confirm)

Immediately after the pre-flight bail-outs pass — **before composing anything or pushing** — ask which pre-push reviews to run. Review before the change leaves the machine is the point: it inspects the local diff on a different model than the implementer and catches gaps (auth / IDOR, DI / SQL, shared-schema propagation) that mocked tests miss.

**Name both explicitly.** *Review arrangement* in `AGENTS.md` gives one subject to each skill — `/impl-review` the change, `/test-review` the tests — and neither offers to run the other. So this question is the only place both are visible at once, and listing just one would silently drop the other from every flow that goes through here. Do NOT auto-run either of them.

**`/settle-comments` is deliberately not on this list.** It is not a review whose return gets estimated; it runs unconditionally as the last step of implementing. Offering it as a checkbox would read as though there is a path that skips it. Say which of three states the change is in:

| State | What to do |
| --- | --- |
| ran | proceed, and say so |
| did not run | **send the user back to it.** The change is unfinished rather than unreviewed, and nothing offered here substitutes for it |
| nothing for it to audit | say that, and proceed |

**The third state is narrow.** It means the change touched only files that carry no comment stock to audit — a skill's `SKILL.md`, prose under `docs/**`, a PR template. It does **not** mean "this change added no comments": `/settle-comments` audits the whole comment stock of every file the change touched, so a change that edits code without adding a comment still has something to audit. Claiming the third state when the second is true is how the step silently stops running.

Per the same protocol, **estimate each one's return before asking** — which layers the change touched, whether the tests moved at all, what an earlier skill in this session already covered — and say which you expect to pay off and which you expect to return nothing. Handing over unpriced checkboxes is the failure this protocol names.

`AskUserQuestion`:

- Question: 「push 前にどのレビューを実行しますか？（それぞれの見込みを添えて提示すること）」
- Options (multi-select; each carries this run's estimate and its reason):
  - 「`/impl-review`（変更そのもの — 実装者とは別モデルの独立・敵対レビュー）」
  - 「`/test-review`（テスト — 分岐 × 意味の網羅とシンボル網羅）」
  - 「実行済み / 不要（このまま進める）」 — continue to Step 2.
  - 「キャンセル」 — abort.

Selecting any review cancels submit-pr and guides the user to run them, in the order listed.

**On any review choice, cancel submit-pr and guide the user to review — do NOT chain a review skill inline and do NOT try to resume this run.** Print:

> submit-pr をキャンセルします。選択したレビュー（<選ばれたスキル名を列挙>）を実行し、指摘を修正してから `/commit` で確定し、改めて `/submit-pr` を実行してください。（clean tree でないと push できないため、レビュー修正の commit を先に済ませる必要があります。次回はこの Step 1 で「実行済み」を選べばそのまま進みます。）

Why a clean cancel rather than a pause-and-resume: a local review commonly produces fixes, which must be committed *before* submit-pr can run at all (the clean-tree precondition in Step 0, and the push in Step 6). Since the working tree will change anyway, there is nothing to "resume" — the next `/submit-pr` is a fresh, cheap run that flows straight through once the fixes are committed. Guiding (not inline-chaining) keeps submit-pr free of a review + fix + commit loop it should not own.

**Depth by change type** — scale the recommendation to what the diff touches (this same scaling also drives the post-PR review at Step 9):

- **Behavior-affecting code** (`.tf` under `usecases/**` / `modules/**` / `env/**`, `.go` under `scripts/**`, declarations under `.github/`) → recommend the review by default.
- **Docs / tooling-dominant changes** (`docs/**`, `*.md`, `.claude/**`, `AGENTS.md`, CI config — no production behavior change) → note the lower ROI so the user can decline quickly; still ask.

Judge the dominant nature of the diff (changed paths / commit prefixes) for the default recommendation, but the user's choice always wins.

## Step 2. Detect Existing PR and Base Branch

```sh
gh pr view --json number,state,baseRefName,headRefName,url,title,body 2>/dev/null
make -s base-branch
```

Branch on the result:

- **PR exists and state is `OPEN`** → "update" path. Base branch is fixed (`baseRefName` from the result). The PR's own base is what the pull request is already merging into; nothing may re-resolve it.
- **PR exists but state is `MERGED` / `CLOSED`** → ask the user via `AskUserQuestion`:
  - Question: 「このブランチには `<state>` 状態の PR #N があります。新規 PR を作成しますか？」
  - Options: 「新規 PR を作成する」 / 「キャンセル」
- **No PR exists** → "create" path. The base is the branch `make base-branch` resolves: the latest release line, read from `origin`'s live state. Do not use `gh repo view --json defaultBranchRef` — the GitHub default branch lags behind the active release line, and a PR opened against it targets a generation-old base.

If `make base-branch` fails, stop and report it rather than guessing a base; opening a pull request against the wrong branch is not something the user can undo by editing the PR.

For the "create" path, confirm the resolved base via `AskUserQuestion` — a backport or a deliberate hotfix target is the case the resolver cannot know about:

- Question: 「ベースブランチをこれで作成しますか？」
- Options: 「`<resolved-base>` を使う」 / 「別のブランチを指定する」

Special early-exit cases:

- "update" path with 0 unpushed commits → tell the user there is nothing to push and stop. Print the existing PR URL.
- "create" path with 0 unpushed commits but the remote branch exists → continue to Step 3 (we will create a PR for whatever is already on the remote).

## Step 3. Gather Context and Read Template

Collect the inputs needed to compose title and body. `<base>` is the base branch decided in Step 2.

```sh
git log <base>..HEAD --pretty=format:'%h %s'                # commit titles
git log <base>..HEAD --pretty=format:'%h%n%s%n%b%n---'      # commit titles + bodies
git diff <base>...HEAD --shortstat                          # diff summary
git diff <base>...HEAD --name-only                          # changed files
```

Read `.github/pull_request_template.md` and use its `#` / `##` headers as the body's sections, in its order. Each section's HTML comment says what goes in it; read it, then strip it.

If the template is absent, stop and report it. Do not invent a substitute structure. Step 4 names some
sections to say where their content comes from — **if a section Step 4 names is not in the template, stop
and report the mismatch** rather than writing it or dropping it. This comparison is the only thing that signals
a renamed template section.

## Step 4. Compose Title and Body

### Title

- Derive from the most significant change. Single-commit PR → use that commit's title (strip the leading `<Prefix>:` only if redundant). Multi-commit PR → summarize the overall intent in Japanese.
- ≤ 70 characters.
- If the branch name embeds an issue number (`feature/1234-...`, `bugfix/5678-...`), include `#1234` in the title naturally.
- For the "update" path: keep the existing PR title unchanged unless the user explicitly asks to change it.

### Body

Fill every template section in Japanese, following its HTML comment. Where a section needs a source the comment does not name, use these:

- **`概要`**: 1–3 sentences summarizing the PR's intent. Use commit messages as the primary source.
- **`変更内容`**: Bullet list grouped by area (for example `ユースケース` / `運用機構` / `CI` / `宣言` / `テスト` / `ドキュメント`). Reference changed files and commit titles. Group meaningfully — do not paste a raw file list.
- **`下した決定`**: the commit bodies, and the run record when delegated from `impl-issue`. What was chosen, and what was not.
- **`ADR が記録を求める判断`**: the record location inside the diff (`git diff <base>...HEAD`). When the diff holds a change
  that likely includes such a decision but its record location is not in the diff, write that fact into this section **without asking** — which file's
  change likely qualifies, and that the record location is not in the diff. Do not leave the section empty, and do not word it
  as though no decision is involved. When no change involves a decision, write the wording the section's comment instructs.
- **`検証`**: the checks that ran, and what they said — not what you concluded.
  **Do not write that a not-wired tool "ran"** — when writing, open `AGENTS.md`
  *Current wiring state* to confirm what is not wired.

### Originating issue and closing keyword

**Write the closing keyword (`Closes #N`) only when you have confirmed that the originating issue is complete.** A number in the
branch name is no basis for closing that issue — a PR that finishes only part of it carries the same name.

1. **Decide the originating issue.** When the caller (`impl-issue`) passed a number, use it; otherwise take the number in the
   branch name (`feature/1234-...`) as the candidate. When neither exists, there is no originating issue; skip the rest of this section.
2. **Read the issue.**

   ```sh
   gh issue view <n> --json url,state,title,body
   ```

   `url` is the exact URL that every later comparison uses. When `state` is `CLOSED`, do not write the closing keyword.
3. **Compare the definition of done with the change, and judge it as one of three.** For each item of the body's 「完成の定義」
   (or 「やることリスト」 when absent), check whether this PR's diff satisfies it. When the caller passed a verdict, re-read its basis and adopt it.

   | Verdict | Meaning |
   | --- | --- |
   | `完了` | This PR (and the already merged PRs) satisfy every item |
   | `一部` | Unsatisfied items remain |
   | `保留` | Some item can be confirmed only after merge (promotion, the owner's work, and so on), or the material for a verdict is insufficient |

4. **Check whether the base is the default branch.** GitHub interprets the keyword only when the PR's base is the default
   branch. On any other base the keyword is ignored, no link is created, and merging does not close the issue
   ([GitHub Docs — Linking a pull request to an issue](https://docs.github.com/en/issues/tracking-your-work-with-issues/using-issues/linking-a-pull-request-to-an-issue)).

   ```sh
   gh repo view --json defaultBranchRef -q .defaultBranchRef.name
   ```

   Read this only to compare. Step 2 chooses the base; the default branch is never used to resolve the base.
   The two differ during a line switch, for a backport, and for a PR aimed at a deploy branch.
5. **Write it into the body.**

   | Verdict | Aimed at the default branch | Any other base |
   | --- | --- | --- |
   | `完了` | `Closes #N` at the end of the body | Write `#N を満たす` and no keyword. A manual link in Development and a manual close after merge are needed (Step 7) |
   | `一部` | `#N の一部`, listing the remaining items | Same |
   | `保留` | `#N の一部`, with the reason for holding and what must be in place for completion | Same |

## Step 5. Confirm with the User

The pre-push impl-review decision was already made at **Step 1** (Phase 0) — do not re-ask it here.

Display the resolved title, base branch, push command, and full body.

When there is an originating issue, also show the following (Step 4 *Originating issue and closing keyword*). Obtain the approval as covering it.
When running standalone (with no caller), also show that Step 8 leaves the comparison result as a PR comment, and include that in this approval.
On the update path when the body does not change, read and show the keyword in the existing body — the body is not rebuilt, but
a keyword left in it takes effect on merge. The keyword is needed only when all three hold: the issue is `OPEN`, the verdict is `完了`, and the base is
the default branch. When the existing body disagrees with that (`Closes #N` is present but not needed, or needed but absent), show the concrete line to add or remove, and obtain a separate approval for editing the body. When approved, fix the body in Step 7
before checking. When not approved, report it as unresolved, and add that merge cannot proceed until it is resolved.

```text
起点の issue: <issue の URL>（判定: 完了 / 一部 / 保留。根拠: <満たした項目・残る項目>）
閉じるキーワード: <書く / 書かない>（base: <base>、既定のブランチ: <default>）
merge で自動で閉じるか: <閉じる / 閉じない>
手の作業: <なし / Development の欄で紐付ける・merge の後に手で閉じる>
```

### Create path

`AskUserQuestion`:

- Question: 「以下の内容で PR を作成しますか？」
- Options:
  - 「この内容で作成する」
  - 「draft で作成する」
  - 「title / body を修正したい」
  - 「キャンセル」

If the user chooses 「title / body を修正したい」, collect free-text feedback, regenerate the relevant section, and re-confirm.

### Update path

Display the unpushed commit list and diff summary. Then ask with the wording required by `CLAUDE.md`:

- Question: 「変更はローカルにコミット済みです。これらの変更をプルリクエストにプッシュしますか？」
- Options: 「push する」 / 「キャンセル」

## Step 6. Push

```sh
# First push (no upstream)
git push -u origin <branch>

# Subsequent push
git push
```

A branch cut from `origin/release/*` (the merged-PR recovery flow in `commit`) has its upstream pointing at that **protected** base, so a bare `git push` would target the protected branch. Always do the first push with the explicit refspec `git push -u origin <branch>` to repoint the upstream at the feature branch; only after that is a bare `git push` safe.

Never use `--force` or `--force-with-lease` unless the user has explicitly requested it.

On push failure (non-fast-forward, permission denied, network error, etc.), report the error verbatim to the user and stop. Do not attempt automatic recovery.

### What pre-push checks

`pre-push` runs only what is too late to find after a push: the scan for secrets, the commit messages, and the shape of the workflows
(`.lefthook.yaml`). **The other checks do not pass through here.** CI owns them, so a push is not "the last check".

When a leak is detected, the first move is to **revoke** the credential, not to remove it from history
([ADR-0302](../../../docs/adr/0302-secret-leak-detection.md) decision 4). Once it is pushed,
rewriting history does not undo the fact of the leak.

At push time CI has not said anything yet. **Do not write 「検証済み」 in the Step 8 report** —
what the checks said is unknown until that run reports it.

## Step 7. Create or Update the PR

### Create the PR

```sh
gh pr create \
  --base "<base-branch>" \
  --title "<title>" \
  --body "$(cat <<'EOF'
<body>
EOF
)" [--draft]
```

### Update the PR

Step 6's push already updated the PR's diff. Do NOT touch the PR's title or body by default.

Only if the user explicitly asked to update them, or Step 5 separately approved a keyword fix in the body, run it before the check below. When only the keyword fix was approved, apply only the approved line additions and removals to the existing body:

```sh
gh pr edit <number> [--title "<new-title>"] [--body "$(cat <<'EOF'
<new-body>
EOF
)"]
```

Only when you created a new PR, stamp it after creating (do not stamp on update):

```bash
make -s closed-loop-mark NAME=prOpenedAt >/dev/null 2>&1 || true   # 窓に段を打刻する（ADR-0703 決定7）。失敗しても止めない
```

### Check the originating issue's link

When there is an originating issue, read the link GitHub actually holds after creating or updating. Having written the keyword
in the body is not evidence that the link exists.

```sh
gh pr view <number> --json closingIssuesReferences --jq '.closingIssuesReferences[].url'
```

Judge by whether it matches the originating issue's URL (the `url` read in Step 4) as a string. When the issue was already
`CLOSED` in Step 4, do not check; write that state into the report (neither the keyword nor a manual close is needed). What follows applies when it is `OPEN`.

| Verdict × base | Expected | Handling after the check |
| --- | --- | --- |
| `完了`, default branch | The URL appears | When it does not, report it as incomplete (with the PR and issue URLs). Review the keyword's spelling in the body and the base |
| `完了`, other base | The keyword does not produce it | When the URL appears, record a match. When it does not, ask a human for the link in the Development field — it can be made only from the web UI, by someone with write permission. Attach the PR and issue URLs. When told it was linked, read again; when it still does not appear, write the two apart: 「画面で紐付けを確かめた / CLI では一致を確かめられず」. Either way, a merge into a branch other than the default does not close the issue, so report that it must be closed manually after merge |
| `一部` / `保留`, default branch | The URL does not appear | When it appears, merge may close the originating issue. Treat it as incomplete until you review the body's keyword and the Development field and remove the link |
| `一部` / `保留`, other base | The URL does not appear | When it appears, merge does not close the issue, but it reads as a completion link. Find where it came from, and treat it as incomplete until it is removed |

When setting or checking was impossible because of connectivity or permissions, report it as **incomplete**, with that fact and the PR and issue URLs.
Do not report as linked anything you could not confirm.

## Step 8. Report

Print the PR URL and a brief summary in Japanese. **Wait for the CI result with `gh pr checks --watch`,
and include its verdict in this report.** If anything failed, read it from the failed step's log and report it
(`AGENTS.md` *Commands to use*) — pulling the whole run's log mixes in a large amount of output unrelated to the failure.
**Do not write 「検証済み」 for a pull request whose checks are failing** (whether it may merge is the same as whether it may be
applied to the real environment; [ADR-0601](../../../docs/adr/0601-change-delivery-path.md) decision 10).

For the create path:

```text
PR を作成しました: <url>
ベース: <base-branch>
タイトル: <title>
コミット数: N
起点の issue: <URL>（判定。closingIssuesReferences の照合: 一致 / 不一致 / 未確認 / 省略（CLOSED）。残る手の作業）
CI: <gh pr checks の最終結果。落ちたものがあればその名前>
```

When there is no originating issue, write the `起点の issue:` line as 「なし」. When the keyword fix was not approved in Step 5,
write on this line the unresolved line and that merge cannot proceed until it is resolved.

**Keep the comparison result.** When there is a caller (`impl-issue`), hand this line to the caller's work record (run record). When there is an originating issue and you ran
standalone, post this line as one PR comment — Step 5's approval covers this post. When you read again after a manual link,
add that final result to the same place too.

For the update path:

```text
PR を更新しました: <url>
追加コミット数: N
起点の issue: <URL>（判定。closingIssuesReferences の照合: 一致 / 不一致 / 未確認 / 省略（CLOSED）。残る手の作業）
CI: <gh pr checks の最終結果。落ちたものがあればその名前>
```

## Step 9. Post-PR Review (confirm)

After the PR URL is reported, **always ask the user whether to run a review** — do not skip this, and do not auto-run one.

**Step 1 already asked about these same two skills, so this step has to earn its second ask.** One thing changed, and it is enough: **`/impl-review` can now post.** Its Step 6 turns each surviving CONFIRMED / PLAUSIBLE into an inline review comment anchored to `path:line`, and it **skips that entirely when no open PR exists** — before the push a review can only print a local report, while here it leaves the findings where the next reader of the PR will see them.

`/test-review` gains nothing from the PR existing, and it is still listed — it is `/impl-review`'s peer under *Review arrangement*, and **neither skill will surface the other**, so dropping it here is the only way it goes missing.

**Name only skills that exist in `.claude/skills/`.** /code-review and /code-review ultra are Claude Code CLI built-ins, not skills of this repository. This step offers the repository's own reviewers; a CLI feature is the user's to reach for, and listing it here put a non-repository command among them.

Use `AskUserQuestion`:

- Question: 「PR を作成/更新しました。レビューを実行しますか？（それぞれの見込みを添えて提示すること）」
- Options:
  - 「`/impl-review`（変更そのもの — 指摘を PR へインラインで投稿できる）」
  - 「`/test-review`（テスト — 分岐 × 意味の網羅とシンボル網羅）」
  - 「レビューしない」

**Estimate each one's return before asking**, the same way Step 1 does — which layers the change touched, whether the tests moved, what already ran in this session. Handing over unpriced checkboxes is the failure *Review arrangement* names. Scale the default recommendation with the **Depth by change type** guidance in Step 1 (behavior-affecting code → recommend by default; docs / tooling-dominant → note the lower ROI). The user's choice always wins.

**`/settle-comments` is not on this list either**, and the same three states apply as at Step 1 — ran / did not run / nothing for it to audit. Say which one holds; do not let it pass silently.

**Report which reviews already ran, and on what scope.** A review answered before the push covered the commits that existed then; commits added in response to it are new, unaudited work (`AGENTS.md` *A response to review is itself unreviewed*). State the unreviewed range — `<last-commit-of-that-review>...HEAD` — so the second ask is priced against what is actually unexamined.

## Step 10. Remove this worktree's compose networks

Finally, remove the docker networks that this worktree's compose project created. A make target that uses the tool runner
starts `docker compose run`, and compose creates the project's `<project>_default` network when it does not exist.
`run --rm` removes the container but leaves the network. As the networks of cleaned-up worktrees pile up, they use up docker's
default address pools, and a make target that needs a new network fails with "all predefined address pools have been fully subnetted".

- **Remove only this worktree's project networks.** Do not use `docker network prune` — it also removes networks that another
  worktree's window is about to use. Read the project name that compose decided from `docker compose config`
  (the `compose` file has no `name:`, so by default it is this worktree's directory name as normalized by compose;
  `COMPOSE_PROJECT_NAME` wins when it is given), and filter by the value of the label compose attaches to networks. If you
  ran make with `COMPOSE_PROJECT_NAME` passed only to make, set the same value before running this. Checkouts with the same
  project name (directories with the same name) share compose resources to begin with (the docker-compose service section of
  `docker/tools/README.md`), so theirs is the same network, and while it is in use it stays, as the next item says.
- **When refused, pass without removing.** While containers of the same project are attached, `docker network rm` refuses.
  When refused, write one line in the report with the network kept and the reason docker returned, verbatim; do not treat it
  as a failure. Do not assume the reason is "in use".
- **No harm to the CI-fix rounds after the PR.** The next `docker compose run` recreates the network when it does not exist.
  However, if this coincides with the moment another window of the same project starts `run`, that `run` can fail. Re-running recreates it.
- **Report what you did as one of removed, kept, skipped, or zero.** When docker is absent or not running, or the project
  name cannot be read, remove nothing and skip (filtering with an empty label value can hit networks that belong to no
  project). Do not treat failing to get the list the same as having zero targets. Read only standard output for the list, and do not mix docker's warnings into the removal targets. The form is built so that it does not stop
  midway even under `set -e` or `pipefail`.

```bash
project=$(docker compose config --format json 2>/dev/null | jq -r '.name // empty' 2>/dev/null) || project=""
if [ -z "${project}" ]; then
  echo "飛ばしました: compose の project 名を読めません（docker か jq が無いか、compose の設定を読めない）"
elif ! nets=$(docker network ls -q --filter "label=com.docker.compose.project=${project}" 2>/dev/null); then
  echo "飛ばしました: project ${project} のネットワークの一覧を取れません: $(docker network ls -q 2>&1 >/dev/null)"
elif [ -z "${nets}" ]; then
  echo "消すものはありません: project ${project} のネットワークは0件です"
else
  printf '%s\n' "${nets}" | while read -r net; do
    [ -n "${net}" ] || continue
    if err=$(docker network rm "${net}" 2>&1 >/dev/null); then
      echo "消しました: ${net}（project ${project}）"
    else
      echo "残しました: ${net}（project ${project}）: ${err}"
    fi
  done
fi
```

Run it at the repository root (where `docker-compose.yaml` is). There is no make entry point — `make help` has no
target that handles docker networks.

## Constraints

- ❌ Push to a protected branch (the list held by the include of `.github/settings/rulesets/common.json`)
- ❌ `git push --force` / `--force-with-lease` (only with explicit user instruction)
- ❌ Auto-update an existing PR's title or body (only on explicit user request, or a keyword fix approved separately at Step 5)
- ❌ Push while the working tree has uncommitted changes
- ❌ Create a PR without user confirmation
- ❌ Push to an existing PR branch without re-confirming with the exact wording required by `CLAUDE.md`
- ✅ Use `.github/pull_request_template.md` as the body skeleton; stop and report when it is absent
- ✅ Japanese title and body
- ✅ HEREDOC for the body when calling `gh pr create` / `gh pr edit`
- ✅ Detect issue number from branch name and surface it in title / body
- ❌ Write `Closes #N` on the strength of the number in the branch name alone. Write the keyword only when the comparison against the definition of done gives `完了` and the base is the default branch
- ✅ When the originating issue is `OPEN`, after creating or updating, check the URLs of `closingIssuesReferences` against the originating issue's URL, and handle them per the table in Step 7. Report anything you could not check as incomplete

## Checklist

Before reporting completion, confirm:

- [ ] Current branch is not a protected branch
- [ ] (required) In Phase 0 (Step 1), confirmed whether to run a pre-push `/impl-review` (when a review was chosen, submit-pr was cancelled and the user was guided to review→fix→commit→re-run)
- [ ] Working tree was clean before the push
- [ ] `gh auth status` passed
- [ ] PR template was read, and every one of its sections is filled in the body
- [ ] Title and body are Japanese
- [ ] Title ≤ 70 characters
- [ ] User confirmation was obtained before the push (mandatory for update path per `CLAUDE.md`)
- [ ] When there is an originating issue, included the verdict (`完了` / `一部` / `保留`), whether the keyword is present, and whether merge closes the issue in what was approved
- [ ] When there is an originating issue, reported the comparison result (or the `CLOSED` state) and the remaining manual work, and left it in the record location of Step 8
- [ ] PR URL was reported to the user
- [ ] (required) After creating/updating the PR, confirmed whether to run a PR-based review (depth scaled by change type)
- [ ] No `--force` was used
- [ ] Targeted only this worktree's compose project networks, and reported one of removed, kept (with docker's reason), skipped, or zero
