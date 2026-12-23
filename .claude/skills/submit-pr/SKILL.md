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
- Current branch is not a protected branch（判定は Step 0）。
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

**保護対象のパターンを写さない**（ADR-0603 決定1-3、`AGENTS.md` *Git 規約*）。単一の宣言は
`.github/settings/branches.json` で、共通の ruleset（`.github/settings/rulesets/common.json`）の include は
そこから生成され、保護対象の全集合と一致することを `make repo-settings-check` が見る。glob を組み直さずに済む生成側を読む:

```sh
git rev-parse --abbrev-ref HEAD
jq -r '.conditions.ref_name.include[]' .github/settings/rulesets/common.json
```

現在のブランチが、その一覧のいずれか（`refs/heads/` を外し、`**/*` を glob として読む）に
当たるなら保護ブランチである。

The four valid working states going into Step 2:

| Upstream | Unpushed commits | Meaning |
| --- | --- | --- |
| none | n/a | First push case |
| set | > 0 | Subsequent push case |
| set | 0 | Nothing to push; PR may still need to be created |
| set | 0 + PR open | Nothing to do (handled in Step 2) |

### Step 1. Pre-push Local Review Gate (confirm)

Immediately after the pre-flight bail-outs pass — **before composing anything or pushing** — ask which pre-push reviews to run. Review before the change leaves the machine is the point: it inspects the local diff on a different model than the implementer and catches gaps (auth / IDOR, DI / SQL, shared-schema propagation) that mocked tests miss.

**Name both explicitly.** The Review Phase Protocol in `AGENTS.md` gives one subject to each skill — `/impl-review` the change, `/test-review` the tests — and neither offers to run the other. So this question is the only place both are visible at once, and listing just one would silently drop the other from every flow that goes through here. Do NOT auto-run either of them.

**`/settle-comments` is deliberately not on this list.** It is not a review whose return gets estimated; it runs unconditionally as the last step of implementing. Offering it as a checkbox would read as though there is a path that skips it. Say which of three states the change is in:

| State | What to do |
| --- | --- |
| ran | proceed, and say so |
| did not run | **send the user back to it.** The change is unfinished rather than unreviewed, and nothing offered here substitutes for it |
| nothing for it to audit | say that, and proceed |

**The third state is narrow.** It means the change touched no file whose comment stock is the subject — a skill's `SKILL.md`, prose under `docs/**`, a PR template. It does **not** mean "this change added no comments": `/settle-comments` audits the whole comment stock of every file the change touched, so a change that edits code without adding a comment still has something to audit. Claiming the third state when the second is true is how the step silently stops running.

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

- **Behavior-affecting code** (`usecases/**` / `modules/**` / `env/**` の `.tf`、`scripts/**` の `.go`、`.github/` 配下の宣言) → recommend the review by default.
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
sections to say where their content comes from —— **if a section Step 4 names is not in the template, stop
and report the mismatch** rather than writing it or dropping it. この照合だけが、テンプレートの節名が変わった
ことを知らせる。

## Step 4. Compose Title and Body

### Title

- Derive from the most significant change. Single-commit PR → use that commit's title (strip the leading `<Prefix>:` only if redundant). Multi-commit PR → summarize the overall intent in Japanese.
- ≤ 70 characters.
- If the branch name embeds an issue number (`feature/1234-...`, `bugfix/5678-...`), include `#1234` in the title naturally.
- For the "update" path: keep the existing PR title unchanged unless the user explicitly asks to change it.

### Body

Fill every template section in Japanese, following its HTML comment. Where a section needs a source the comment does not name, use these:

- **概要**: 1–3 sentences summarizing the PR's intent. Use commit messages as the primary source.
- **変更内容**: Bullet list grouped by area (ユースケース / 運用機構 / CI / 宣言 / テスト / ドキュメント など). Reference changed files and commit titles. Group meaningfully — do not paste a raw file list.
- **下した決定**: commit の本文と、`impl-issue` から委譲されたなら その run record。何を選び、何を選ばなかったか。
- **ADR が記録を求める判断**: diff（`git diff <base>...HEAD`）の中の記録先。判断を含みそうな変更が
  diff に在るのに、その記録先が diff に見当たらないときは、**訊かずに**その事実 —— どのファイルの
  変更が当たりそうか、記録先が diff に無いこと —— をこの節へ書く。空にも、判断を含まないという
  書き方にもしない。判断を含む変更が無ければ、節のコメントが指示する文言で書く。
- **検証**: 実行した検査と、それが何と言ったか。結論したことではなく。
  **未配線の道具について「実行した」と書かない** —— 何が未配線かは、書くときに `AGENTS.md`
  *現在の配線状態* を開いて確かめる。

### 起点の issue と閉じるキーワード

**閉じるキーワード（`Closes #N`）は、起点の issue の完了を確かめたときだけ書く。** ブランチ名に番号が
在ることは、その issue を閉じてよいことの根拠にならない —— 一部だけを済ませる PR も同じ名前を持つ。

1. **起点の issue を決める。** 呼び手（`impl-issue`）が番号を渡していればそれ、無ければブランチ名の
   番号（`feature/1234-...`）を候補にする。どちらも無ければ起点の issue は無いとして、この節の残りを飛ばす。
2. **issue を読む。**

   ```sh
   gh issue view <n> --json url,state,title,body
   ```

   `url` が以後の照合に使う正確な URL である。`state` が `CLOSED` なら、閉じるキーワードを書かない。
3. **完成の定義と変更を突き合わせ、3つのどれかに判定する。** 本文の「完成の定義」（無ければ「やることリスト」）
   の項目ごとに、この PR の diff が満たすかを見る。呼び手が判定を渡していれば、その根拠を読み直して採る。

   | 判定 | 意味 |
   | --- | --- |
   | 完了 | すべての項目を、この PR（と merge 済みの PR）が満たす |
   | 一部 | 満たさない項目が残る |
   | 保留 | merge の後にしか確かめられない項目がある（昇格・所有者の作業など）か、判定の材料が足りない |

4. **base が既定のブランチかを確かめる。** GitHub がキーワードを解釈するのは、PR の base が既定のブランチの
   ときだけである。それ以外の base では、キーワードは無視され、紐付けも作られず、merge しても issue は閉じない
   （[GitHub Docs — Linking a pull request to an issue](https://docs.github.com/en/issues/tracking-your-work-with-issues/using-issues/linking-a-pull-request-to-an-issue)）。

   ```sh
   gh repo view --json defaultBranchRef -q .defaultBranchRef.name
   ```

   これは比べるためだけに読む。base を選ぶのは Step 2 であり、既定のブランチは base の解決に使わない。
   線の切り替えの間、backport、デプロイブランチ宛ての PR で、2つは食い違う。
5. **本文へ書く。**

   | 判定 | 既定のブランチ宛て | それ以外の base |
   | --- | --- | --- |
   | 完了 | 本文の末尾に `Closes #N` | `#N を満たす` と書き、キーワードを書かない。Development の手の紐付けと、merge の後に手で閉じることが要る（Step 7） |
   | 一部 | `#N の一部`。残る項目を書く | 同じ |
   | 保留 | `#N の一部`。保留の理由と、何がそろえば完了かを書く | 同じ |

## Step 5. Confirm with the User

The pre-push impl-review decision was already made at **Step 1** (Phase 0) — do not re-ask it here.

Display the resolved title, base branch, push command, and full body.

起点の issue があれば、次も並べる（Step 4 の *起点の issue と閉じるキーワード*）。承認はこれを含めたものとして得る。
単独で走らせたとき（呼び手が居ないとき）は、Step 8 で照合の結果を PR のコメントに残すことも示し、この承認に含める。
update path で本文を変えないときは、既存の本文にあるキーワードを読んで示す —— 本文は作り直さないが、
残っているキーワードは merge で効く。キーワードが要るのは、issue が `OPEN`・判定が完了・base が既定のブランチの
3つがそろうときだけである。既存の本文がそれと食い違っていれば（要らないのに `Closes #N` が在る、要るのに無い）、足すか外すかを具体的な行で示し、本文の編集の承認を別に得る。承認されたら Step 7 で
本文を直してから照らす。承認されなければ未解決として報告し、解くまで merge へ進めないことを添える。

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

If the user chooses "修正したい", collect free-text feedback, regenerate the relevant section, and re-confirm.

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

### pre-push が見るのは秘密の混入だけである

`pre-push` は `make secret-scan` と `make trufflehog-scan` だけを走らせる（`.lefthook.yaml`）。**重いゲートはここを通らない。**
それらは `pre-commit` と CI が持つので、push は「最後の検査」ではない。

混入を検出した場合の第一手は当該資格情報の**失効**であり、履歴からの除去ではない
（[ADR-0302](../../../docs/adr/0302-secret-leak-detection.md) 決定4）。push 済みであれば、
履歴を書き換えても漏洩の事実は取り消せない。

push した時点では CI がまだ何も言っていない。**Step 8 の報告で「検証済み」と書かないこと** ——
検査が何と言ったかは、その run が出すまで分からない。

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

Only if the user explicitly asked to update them, or Step 5 separately approved a keyword fix in the body, run it before the check below. キーワードの修正だけが承認されたときは、既存の本文に承認された行の追加・削除だけを当てる:

```sh
gh pr edit <number> [--title "<new-title>"] [--body "$(cat <<'EOF'
<new-body>
EOF
)"]
```

PR を新しく作ったときだけ、作った後に打刻する（更新では打たない）:

```bash
make -s closed-loop-mark NAME=prOpenedAt >/dev/null 2>&1 || true   # 窓に段を打刻する（ADR-0703 決定7）。失敗しても止めない
```

### 起点の issue の紐付けを照らす

起点の issue があれば、作成・更新の後に、GitHub が実際に持っている紐付けを読む。本文にキーワードを書いた
ことは、紐付けが在ることの証拠にならない。

```sh
gh pr view <number> --json closingIssuesReferences --jq '.closingIssuesReferences[].url'
```

起点の issue の URL（Step 4 で読んだ `url`）と、文字列として一致するかで判定する。Step 4 で issue が既に
`CLOSED` だったときは照らさず、その状態を報告に書く（キーワードも手の close も要らない）。以下は `OPEN` のときである。

| 判定 × base | 期待 | 照合の後の扱い |
| --- | --- | --- |
| 完了・既定のブランチ | URL が出る | 出なければ未完了として報告する（PR と issue の URL を添える）。本文のキーワードの綴りと base を見直す |
| 完了・それ以外 | キーワードからは出ない | URL が出ていれば一致として記録する。出ていなければ、Development の欄の紐付けを人へ頼む —— web の画面からしかできず、書き込み権限の人が行う。PR と issue の URL を添える。紐付けたと聞いたら読み直し、それでも出なければ「画面で紐付けを確かめた / CLI では一致を確かめられず」と分けて書く。どちらでも、既定のブランチ以外への merge では閉じないので、merge の後に手で閉じる必要を報告する |
| 一部・保留・既定のブランチ | URL が出ない | 出たら、merge で起点の issue が閉じるおそれがある。本文のキーワードと Development の欄を見直して外すまで、未完了として扱う |
| 一部・保留・それ以外 | URL が出ない | 出たら、merge では閉じないが、完了の紐付けとして読まれる。どこから来たかを調べ、外すまで未完了として扱う |

設定や照合が、接続・権限の都合でできなかったときは、その事実と PR・issue の URL を添えて**未完了**と報告する。
確かめられなかったものを「紐付けた」と書かない。

## Step 8. Report

Print the PR URL and a brief summary in Japanese. **CI の結果を `gh pr checks --watch` で待ち、
その判定をこの報告に含める。** 落ちたものがあれば、失敗したステップのログから読んで報告する
（`AGENTS.md` *使うコマンド*）—— 実行全体のログを引くと、失敗と無関係な出力が大量に混じる。
**検査が落ちている Pull Request を「検証済み」と書かない**（merge の可否は実環境への適用の可否と
同義である。[ADR-0601](../../../docs/adr/0601-change-delivery-path.md) 決定10）。

For the create path:

```text
PR を作成しました: <url>
ベース: <base-branch>
タイトル: <title>
コミット数: N
起点の issue: <URL>（判定。closingIssuesReferences の照合: 一致 / 不一致 / 未確認 / 省略（CLOSED）。残る手の作業）
CI: <gh pr checks の最終結果。落ちたものがあればその名前>
```

起点の issue が無ければ、`起点の issue:` の行を「なし」と書く。Step 5 でキーワードの修正が承認されなかったときは、
未解決の行と、解くまで merge へ進めないことをこの行に書く。

**照合の結果を残す。** 呼び手（`impl-issue`）が居れば、この行を呼び手の作業記録（run record）へ渡す。起点の issue があって単独で
走らせたときは、この行を PR のコメントとして1つ投稿する —— Step 5 の承認はこの投稿を含む。手の紐付けの後に
読み直したら、その最終の結果も同じ場所へ足す。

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

`/test-review` gains nothing from the PR existing, and it is still listed — it is `/impl-review`'s peer under the Review Phase Protocol, and **neither skill will surface the other**, so dropping it here is the only way it goes missing.

**Name only skills that exist in `.claude/skills/`.** /code-review and /code-review ultra are Claude Code CLI built-ins, not skills of this repository. This step offers the repository's own reviewers; a CLI feature is the user's to reach for, and listing it here put a non-repository command among them.

Use `AskUserQuestion`:

- Question: 「PR を作成/更新しました。レビューを実行しますか？（それぞれの見込みを添えて提示すること）」
- Options:
  - 「`/impl-review`（変更そのもの — 指摘を PR へインラインで投稿できる）」
  - 「`/test-review`（テスト — 分岐 × 意味の網羅とシンボル網羅）」
  - 「レビューしない」

**Estimate each one's return before asking**, the same way Step 1 does — which layers the change touched, whether the tests moved, what already ran in this session. Handing over unpriced checkboxes is the failure the Review Phase Protocol names. Scale the default recommendation with the **Depth by change type** guidance in Step 1 (behavior-affecting code → recommend by default; docs / tooling-dominant → note the lower ROI). The user's choice always wins.

**`/settle-comments` is not on this list either**, and the same three states apply as at Step 1 — ran / did not run / nothing for it to audit. Say which one holds; do not let it pass silently.

**Report which reviews already ran, and on what scope.** A review answered before the push covered the commits that existed then; commits added in response to it are new, unaudited work (`AGENTS.md` *レビューへの応答は、それ自体が未レビューである*). State the unreviewed range — `<そのレビューの最後の commit>...HEAD` — so the second ask is priced against what is actually unexamined.

## Step 10. この worktree の compose のネットワークを消す

最後に、この worktree の compose project が作った docker のネットワークを消す。ツールランナーを使う make は
`docker compose run` を起動し、compose は project の `<project>_default` のネットワークが無ければ作る。
`run --rm` はコンテナを消すがネットワークを残す。片付けた worktree の分が溜まると docker の既定のアドレスの枠を
使い切り、新しいネットワークを要する make が「all predefined address pools have been fully subnetted」で落ちる。

- **この worktree の project の分だけを消す。** `docker network prune` は使わない —— ほかの worktree の窓が
  使う直前のネットワークまで消す。project 名は compose が決めたものを `docker compose config` から読み
  （`compose` のファイルに `name:` は無く、既定ではこの worktree のディレクトリ名を compose が正規化したものになる。
  `COMPOSE_PROJECT_NAME` を与えていればそれが勝つ）、compose がネットワークに付ける label の値で絞る。make にだけ
  `COMPOSE_PROJECT_NAME` を渡して走らせたなら、同じ値を与えてから打つ。同じ project 名の checkout（同じ名前の
  ディレクトリ）は compose の資源をもともと共有する（`docker/tools/README.md` の docker-compose サービスの節）ので、
  その分も同じネットワークであり、使用中なら次の箇条のとおり残る。
- **断られたら消さずに通る。** 同じ project のコンテナが繋がっている間、`docker network rm` は断る。断られたら、
  残したネットワークと docker が返した理由をそのまま報告に1行書き、失敗にしない。理由を「使用中」と決め打ちしない。
- **PR の後の CI の直しの回には害が無い。** 次の `docker compose run` が、ネットワークが無ければ作り直す。
  ただし同じ project の別の窓が `run` を起動する瞬間と重なると、その `run` は落ちうる。走らせ直せば作り直す。
- **何をしたかを、消した・残した・飛ばした・0件のどれかで報告する。** docker が無いか動いていない、または project 名を
  読めないときは何も消さずに飛ばす（label の値を空のまま絞ると、どの project のものでもないネットワークに
  当たりうる）。一覧を取れなかったことと、対象が0件だったことを同じに扱わない。一覧は標準出力だけを読み、docker の警告を削除の対象に混ぜない。`set -e` や `pipefail` の下でも
  途中で止まらない形にしてある。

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

リポジトリの直下（`docker-compose.yaml` の在る所）で打つ。make の入口は無い —— `make help` に docker の
ネットワークを扱う target は無い。

## Constraints

- ❌ Push to a protected branch（`.github/settings/rulesets/common.json` の include が持つ一覧）
- ❌ `git push --force` / `--force-with-lease` (only with explicit user instruction)
- ❌ Auto-update an existing PR's title or body (only on explicit user request, or a keyword fix approved separately at Step 5)
- ❌ Push while the working tree has uncommitted changes
- ❌ Create a PR without user confirmation
- ❌ Push to an existing PR branch without re-confirming with the exact wording required by `CLAUDE.md`
- ✅ Use `.github/pull_request_template.md` as the body skeleton; stop and report when it is absent
- ✅ Japanese title and body
- ✅ HEREDOC for the body when calling `gh pr create` / `gh pr edit`
- ✅ Detect issue number from branch name and surface it in title / body
- ❌ ブランチ名の番号だけを根拠に `Closes #N` を書く。キーワードは、完成の定義と突き合わせて完了と判定し、base が既定のブランチのときだけ書く
- ✅ 起点の issue が `OPEN` なら、作成・更新の後に `closingIssuesReferences` の URL を起点の issue の URL と照らし、Step 7 の表に従って扱う。照らせなかったものは未完了と報告する

## Checklist

Before reporting completion, confirm:

- [ ] Current branch is not a protected branch
- [ ] (必須) Phase 0 (Step 1) で push 前 `/impl-review` の実行可否を確認した（レビューを選んだら submit-pr はキャンセルし、review→fix→commit→再実行へ案内）
- [ ] Working tree was clean before the push
- [ ] `gh auth status` passed
- [ ] PR template was read, and every one of its sections is filled in the body
- [ ] Title and body are Japanese
- [ ] Title ≤ 70 characters
- [ ] User confirmation was obtained before the push (mandatory for update path per `CLAUDE.md`)
- [ ] 起点の issue があれば、判定（完了 / 一部 / 保留）とキーワードの有無と merge で閉じるかを、承認の内容に含めた
- [ ] 起点の issue があれば、照合の結果（または `CLOSED` の状態）と残る手の作業を報告し、Step 8 の記録先に残した
- [ ] PR URL was reported to the user
- [ ] (必須) PR 作成/更新後に PR ベースのレビュー実行可否を確認した（深さは変更種別でスケール）
- [ ] No `--force` was used
- [ ] この worktree の compose project のネットワークだけを対象にし、消した・残した（docker の理由つき）・飛ばした・0件のどれかを報告した
