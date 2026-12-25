> このファイルは `SKILL.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。スキル（役）としては読み込まれません。

# Commit

`/commit` で起動された。引数の文字列: `$ARGUMENTS`

このコマンドは、作業ツリーの未コミットの変更を分析し、適切な粒度とプロジェクトの接頭辞の規約で1つ以上の git commit を作る。commit message は `CLAUDE.md` に従い、すべて日本語で書く。

このコマンドは、どの commit でも意図して lefthook を迂回する（`git commit --no-verify`）。複数の commit へ分けるあいだに pre-commit の検査（`make actions-lint` / `make md-lint` / `make go-test` ほか）が N 回走らないようにするためである。代わりに、すべての commit が成功した後、手順 6 が `lefthook run pre-commit --force` で pre-commit の hook 全体を1回走らせ、`make ai-go-fmt` と合わせて1回の検証の回とする。これが成り立つのは `--force` の flag による。このコマンドがすべてを stage して commit した後は作業ツリーが clean なので、素の `lefthook run pre-commit` はどのコマンドも飛ばす（"no matching staged files"）。`--force` はそれでも hook を走らせる。本物の hook を駆動するので、ゲートは `.lefthook.yaml` と揃ったままになり、コマンドは並列に走る。

## 手順 0. 自動整形

整形の修正を吸収するため、最初に `make ai-go-fmt` を1回走らせる。後に続く差分の点検から最もよくある雑音の源が消え、手順 6 の検証が整形だけで落ちる見込みが下がる。

```sh
make ai-go-fmt
```

`make go-fmt` は `scripts/` の Go だけを整形する。Markdown の体裁は `make md-fix` が持つが、
そちらはリポジトリ全体に効くので手順 0 では走らせない —— この変更と無関係なファイルを巻き込む。

`make ai-go-fmt` が失敗したら、中止して失敗をユーザーへ報告する。続けない。それが生んだ変更は作業ツリーへ取り込まれ、手順 2 で点検する変更の候補の一部になる。

## 手順 1. 事前の確認

次を並列に走らせる。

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

**保護対象のパターンを写さない**（ADR-0603 決定1-3、`AGENTS.md` *Git 規約*）。単一の宣言は
`.github/settings/branches.json` で、共通の ruleset（`.github/settings/rulesets/common.json`）の include は
そこから生成され、保護対象の全集合と一致することを `make repo-settings-check` が見る。glob を組み直さずに済む生成側を読む:

```sh
git rev-parse --abbrev-ref HEAD
jq -r '.conditions.ref_name.include[]' .github/settings/rulesets/common.json
```

現在のブランチが、その一覧のいずれか（`refs/heads/` を外し、`**/*` を glob として読む）に
当たるなら保護ブランチである。

現在の HEAD の commit hash を `ORIGINAL_HEAD` として保存する。手順 5 で何かが失敗したときの巻き戻し先である。

次のいずれかに当たるなら中止する（commit しない）。

- 現在のブランチが**保護ブランチ**である（判定は上記）。`AGENTS.md` の git の規則に従い、保護ブランチへは決して commit しない。ユーザーへ伝え、先に feature ブランチ（例: `feature/<issue-or-topic>`）を作るよう頼む。
- staged と unstaged の porcelain の出力がどちらも空である。commit するものが無いと伝えて止まる。
- `MERGE_HEAD` / `CHERRY_PICK_HEAD` / `REBASE_HEAD` のいずれかが立っている。リポジトリが操作の途中なので、先にそれを片付けるよう頼む。

### マージ済みの PR の確認（現在のブランチの PR が既にマージ済みなら、新しいブランチを勧める）

ブランチが保護ブランチの中止を通った後、現在のブランチに紐づく pull request が既に**マージ済み**かを確かめる。PR がマージ済みのブランチへ新しい commit を足すのは、ほぼ常に意図していない —— commit は、もう base へ流れない死んだブランチへ積み上がり、後の `submit-pr` はマージ済みの PR を開き直すか更新しようとする。

次を走らせる（gh CLI。`gh` が無い、認証されていない、remote が無いときは穏当に退く —— その場合はこの確認を飛ばして続ける）。

```sh
gh pr view --json number,state,mergedAt,baseRefName,headRefName,url 2>/dev/null
```

結果を次のように読む。

- **PR が見つからない、または `gh` が使えない** → 通常どおり続ける（何もしない）。
- **`state` が `OPEN`** → 通常の「既存の PR のブランチ」の場合である。続ける。PR のブランチについての push の前に訊く規則は、手順 7 が既に強制している。
- **`state` が `MERGED`**（または `mergedAt` が null でない）→ commit の前に止まり、`AskUserQuestion` で（最新の）base から新しいブランチを切ることを勧める。
  - 質問: 「現在のブランチ `<headRefName>` は PR #`<number>` が既にマージ済みです。このままコミットすると、base に流れない死んだブランチに積み増しになります。新しいブランチを切って作業しますか？」
  - 選択肢:
    - 「新しいブランチを切る（推奨）」 —— 保留中の変更から導いたブランチ名（例: `feature/<topic>`）を提案して確認し、base を最新にして切り替える。

      ```sh
      BASE=$(make -s base-branch)
      test -n "$BASE" || { echo "ベースブランチを解決できませんでした"; exit 1; }
      git fetch origin "$BASE"
      git switch -c <new-branch> "origin/$BASE"
      ```

      ここでの base は、`make base-branch` が `origin` の生きた状態から解決する**現在の**有効なリリース線であり、マージ済みの PR の `baseRefName` ではない。そのフィールドは古い作業がマージされた線を記録しているだけで、その後に新しいリリース線が開いていることは十分ありうる。そこから枝分かれすると、新しい作業は1世代遅れで始まる。`gh repo view --json defaultBranchRef` が答えにならない理由も同じで、GitHub の既定のブランチも有効な線より遅れる。`git switch -c … origin/release/*` は新しいブランチの upstream を**保護された** base に設定するので、後の push は明示の refspec（`git push -u origin <new-branch>`）を使い、決して素の `git push`（保護された base を狙う）を使わないことに注意する。未コミットの作業ツリーの変更は新しいブランチへ持ち越されるので、そこで通常の流れ（手順 2 以降）を続ける。**例外:** `--dry-run` のもとではブランチを切り替えない —— 警告と勧めるコマンドを示すだけにして、dry-run の提案へ進む。
    - 「このブランチのまま続ける」 —— ユーザーはマージ済みのブランチへ commit することを受け入れている。現在のブランチで続ける。
- **`state` が `CLOSED`**（マージされずに閉じられた）→ 止めないが、ユーザーへ一度だけ伝え（ブランチの PR は閉じられている）、続ける。

`.lefthook.yaml` が在れば読み、`pre-commit:` のコマンドの項目の一覧を取り出す。一覧は手順 4 で表示し、分割のあいだに何が飛ばされるかをユーザーが分かるようにする。その後、手順 6 が `lefthook run pre-commit --force` で hook 全体を走らせ直す。`.lefthook.yaml` が無ければ、そのことを書き留めて続ける（手順 6 は `make ai-go-fmt` だけを走らせる形に退く）。

`$ARGUMENTS` を解釈する。

| Flag | 効果 |
| --- | --- |
| `--dry-run` | 分け方の提案を作るが、stage も commit もしない。 |
| `--scope=staged` | 現在 stage されている変更だけを扱う。 |
| `--scope=all` | staged と unstaged の両方を扱う（既定）。 |

## 手順 2. 変更の点検

各変更の性質を理解するため、詳しい差分を集める。

```sh
git diff --staged                     # full staged diff
git diff                              # full unstaged diff
git diff --staged --name-only
git diff --name-only
```

次を**同乗するファイル**として扱う —— それだけで commit を作らず、それを生んだ元の変更に同乗させる。

- 生成区間と生成された宣言: `README.md` の terraform-docs 区間、`.terraform.lock.hcl`、
  `docker/images-pin.toml`、`.github/actions-pin.toml`、および `make egress-apply` /
  `make versions-apply` が書くインラインブロック

例: `.github/egress.toml` の変更は、生成し直した bullfrog の `with:` ブロックを同じ commit に連れてくる。`mise.toml` の version の引き上げは、`docker/tools/Dockerfile` の `FROM` と `scripts/go.mod` の `go` ディレクティブ（`make versions-apply` の出力）を同じ commit に連れてくる。

## 手順 3. 接頭辞の一覧

commit ごとに、次の接頭辞のちょうど**1つ**を使う（先頭大文字、英語、末尾にコロン）。

| 接頭辞 | 目的 | 例 |
| --- | --- | --- |
| `Feat:` | 新しい能力 | `usecases/` の下の新しいユースケース、新しいゲート、`scripts/` の下の新しい運用の道具 |
| `Fix:` | バグ修正（意図から外れた振る舞いを正す） | エラー処理の修正、ロジックの訂正 |
| `Refactor:` | 外から見た振る舞いを変えない内部の整理 | 関数の分割、改名、責務の移動、層の組み直し |
| `Perf:` | 性能の改善 | クエリの最適化、N+1 の解消、割り当ての削減 |
| `Docs:` | 文書の変更 | `README*`、`docs/`、ADR、コードコメント、リリースノート |
| `Test:` | テストの追加・修正 | `*_test.go`、テストの fixture、テストの helper |
| `Build:` | ビルドの仕組み、依存、道具 | `Dockerfile`、`scripts/go.mod` / `go.sum`、`Makefile`、`.makefiles/**`、`mise.toml` |
| `CI:` | CI/CD の設定 | `.github/workflows/**`、`.lefthook.yaml`、GitHub Actions まわり |
| `Chore:` | その他の雑務 | `.gitignore`、エディタの設定、`.claude/**`、そのほかの小さな作業 |
| `Style:` | ロジックに影響しない整形だけの変更 | `make go-fmt` / `make md-fix` の出力 |
| `Revert:` | 既存の commit の取り消し | `git revert` の出力、またはそれと等価な手での取り消し |

この一覧の外の接頭辞を作らない。迷ったら最も近いものを選ぶ（ほとんどは `Feat` / `Fix` / `Refactor` のいずれか）。

### パスからの手がかり

| パスのパターン | 接頭辞の候補 |
| --- | --- |
| `usecases/**/*.tf`、`modules/**/*.tf`、`env/**/*.tf` | `Feat` / `Fix` / `Refactor`（差分から判断する） |
| `scripts/**/*.go`（テスト以外） | `Feat` / `Fix` / `Refactor` / `Perf`（差分から判断する） |
| `**/*_test.go`、`**/*.tftest.hcl` | `Test` |
| `docs/adr/**` | `Docs`、番号だけが動くなら `Refactor` |
| `usecases/<use-case>/README.md`、`docs/**/*.md`、`README*.md`、`AGENTS.md` | `Docs` |
| `Dockerfile`、`docker/**`、`scripts/go.mod`、`scripts/go.sum`、`Makefile`、`.makefiles/**`、`mise.toml` | `Build` |
| `.github/workflows/**`、`.github/actions/**`、`.lefthook.yaml`、`.github/egress.toml` | `CI` |
| `.gitignore`、`.claude/**`、エディタの設定 | `Chore` |

## 手順 4. 分け方の提案

適切な粒度で、commit の提案の一覧を作る。各項目は次の形にする。

```txt
[N] <Prefix>: <short Japanese title>
    files:
      - path/to/file1
      - path/to/file2
    rationale: <why these belong in one commit>
```

### 粒度の指針

- **1つの意味の変更 = 1つの commit。** 機能・リファクタ・修正を1つの commit に混ぜない。
- **テストは、それが覆う実装と同じ commit に置いてよい**（新しい handler とそのテストは一緒に置く）。既存のコードへテストを足すだけなら、単独の `Test:` の commit にする。
- **生成物は、その元の変更と同じ commit に置く。** `make egress-apply` /
  `make versions-apply` / `make pin-actions-apply` / `make pin-images-apply` の出力は、それを生んだ宣言と同じ
  commit に属する —— 生成されたブロックを伴わずに commit した宣言は、
  すぐ次の commit で検査を赤くする。
- **`docs/adr/**` の番号の振り直しは、それが触れるすべての参照と合わせて1つの commit にする**（ADR-0001 決定7）。
  分けると、分けているあいだずっと、ツリーは壊れた参照を抱える。
- **整形だけの変更は単独の `Style:` の commit にする。** 手順 0 の `make go-fmt` が生んだ出力は、明らかに同じ変更の一部なら、既存の適切なグループへ取り込んでよい。無関係なら、別の `Style:` の commit として示す。
- **`Docs:` は既定で単独にする。** 例外: 文書が新しい機能の一部であるとき（例: 新しいパッケージと一緒に足す README）は、同じ commit に置いてよい。
- **1つの commit に1つの接頭辞。** 2つ書きたくなったら、分け方が誤っている。

### lefthook の告知

分け方の提案と一緒に、commit の段では**飛ばされる**が、検証のゲートとして**手順 6 でまとめて走らせ直す**（`lefthook run pre-commit --force`）lefthook のコマンドを表示する。一覧は `.lefthook.yaml` から動的に読む（一覧は設定であり、決め打ちにしない）。
**出力の形だけを示す** —— 中身を写した例示は、`.lefthook.yaml` が増えた日に黙って古くなる:

```txt
This command will run `git commit --no-verify` on every commit.
The following lefthook pre-commit commands will be SKIPPED during commits but
re-run together in Step 6 via `lefthook run pre-commit --force` after all commits succeed:
  - <name>            (<run>)
  - …（`.lefthook.yaml` の `pre-commit.commands.*` をすべて、宣言順に）
Plus `make go-fmt` as a final formatting pass.
```

**列挙を手で書き写さない。** `.lefthook.yaml` が増えたとき、写した一覧は黙って古くなる。

### 確認

`AskUserQuestion` で提案を確認する。

- 質問: 「提案したコミット分割でよいですか？」
- 選択肢: 「この提案で進める」 / 「修正したい箇所を指摘する」

`--dry-run` が付いているときは、提案を表示して止まる。stage も commit もしない。

## 手順 5. 各 commit の実行

承認された各グループについて、次を順に走らせる。

```sh
# Stage only the files belonging to this group (never use -A / .)
git add path/to/file1 path/to/file2

# HEREDOC is required (preserves the title / blank line / body / footer layout).
# --no-verify is intentional: lefthook is bypassed by design (see Step 4 notice).
git commit --no-verify -m "$(cat <<'EOF'
<Prefix>: <short Japanese title>

<Optional body: what changed and why>

Co-Authored-By: Claude {running model} <noreply@anthropic.com>
EOF
)"
```

### commit message の規則

- **title**: `<Prefix>: <Japanese title>`。50 文字以内を目安にする。
- **body**: 任意。書くなら title の後に空行を1行置き、72 文字前後で折り返す。「何を」より「なぜ」を優先する。
- **言語**: 日本語（`CLAUDE.md` の出力の規則に従う）。
- **`Co-Authored-By` の footer**: 必須。`Claude <model> <noreply@anthropic.com>` の形で、`<model>` は commit を実際に実行しているモデルの名乗りを、harness が述べるとおりに書く（例: `Opus 5 (1M context)`）—— 推測しない。このファイルに version の番号を書かない。同じ事実が2箇所に在ることになり、誰も読み返さない側の写しが古くなる。
- **`Refs:` の footer（レビューを反映した commit だけ）**: commit が `/impl-review` か `/test-review` の指摘を反映するときは、どの指摘かを body に書く。通常の commit では省く。
- **HEREDOC**: 必須（title・空行・body・footer の並びを崩さない）。
- **`--no-verify`**: このコマンドが作るすべての commit で必須。これはプロジェクト全体の規則からの、このコマンドに限った明示の切り出しである。理由は手順 4 に書いてある（lefthook は分割のあいだに N 回ではなく、push の前に手で1回走らせる）。
- **`-a`、`git add -A`、`git add .` を決して使わない。** ファイルは常に名前で stage する（`.env` や資格情報を巻き込まないため）。
- **`--no-gpg-sign` と `--amend` は引き続き禁止する**（`--amend` は `permissions.deny` でも強制的に塞がれている）。直前の commit を直すには、`git reset`（mixed —— 決して `--hard` にしない）ですべてを unstage し、意図したファイルを `git add` し直して commit し直す。素の `git reset --soft` は古い index の項目を残しうるので、mixed の reset と明示の add し直しを選ぶ。

### エラーの扱い

どれかのグループで `git add` か `git commit` が失敗したら（ファイルパスの打ち間違い、事前の確認をすり抜けた操作途中の状態、GPG の署名の失敗など）:

1. 以降の commit をすぐに止める。次のグループへ進まない。
2. ユーザーへ報告する。
   - どのグループが失敗したか（`[k]` の番号と提案した title）
   - 失敗したコマンドから取った stderr
   - この回で既に作った commit: `git log --oneline <ORIGINAL_HEAD>..HEAD`
3. `AskUserQuestion` でどう回復するかを訊く。
   - 質問: 「ここまでに作成したコミットをどうしますか？」
   - 選択肢:
     - 「ロールバックする (`git reset --mixed <ORIGINAL_HEAD>`)」 —— HEAD を保存した `ORIGINAL_HEAD` へ巻き戻し、すべての変更を作業ツリーに残し、index を空にする
     - 「そのまま残して停止する」 —— 途中までの commit を残し、制御をユーザーへ返す
4. ユーザーが巻き戻しを選んだら、`git reset --mixed <ORIGINAL_HEAD>` を走らせ、`git status` と `git log --oneline -n 3` で確かめる。決して `--hard` を使わない。

## 手順 6. 検証

すべての commit が成功した後、`lefthook run pre-commit --force` で lefthook の `pre-commit` の hook 全体を1回走らせ、続けて最後の整形の回として `make ai-go-fmt` を走らせる。`--force` の flag は欠かせない。commit は `--no-verify` で作られ、作業ツリーはもう clean なので、素の `lefthook run pre-commit` はどのコマンドも飛ばす（"no matching staged files"）。`--force` は stage の状態にかかわらず hook 全体を走らせる。（手で列挙したコマンドの一覧ではなく）本物の hook を駆動するので、このゲートは `.lefthook.yaml` と揃ったままになり —— 新しく足された `pre-commit` のコマンドは自動で拾われる —— lefthook はそれらを並列に走らせる（`parallel: true`）ので、順に走らせ直すよりずっと速い。

`lefthook run pre-commit --force` は `.lefthook.yaml` の `pre-commit.commands.*` をそのまま
並列で実行する。**手で列挙した一覧に置き換えないこと** —— 置き換えると、新しく足された検査が
このスキル経由の検証から静かに落ちる。

**hook は CI の代替ではない**（ADR-0501 決定26）。ここが通ったことは、CI が通ることの証拠ではない。
`.lefthook.yaml` が持つのは「壊れた状態を CI へ到達させない第一段」だけである。

### 手順

1. `lefthook run pre-commit --force` を走らせる。`pre-commit.commands.*` の下のすべてのコマンドを（commit した状態を映す）作業ツリーに対して実行し、どれかのコマンドが失敗すれば 0 でない終了コードで終わる。`.lefthook.yaml` が無いか `lefthook` が入っていなければ、3 へ飛び（`make ai-go-fmt` だけを走らせる）、そのことを書き留める。
2. lefthook のコマンドごとの要約を読む —— 各コマンドを ✔️ / ❌ と所要時間とともに並べている。
3. `make ai-go-fmt` を走らせる。それが追跡中のファイルを変えたら、差分をユーザーへ示す —— commit した状態が整形しきれていなかったことを意味し、その修正を stage して commit するかはユーザーが決める。
4. 結果をユーザーへ要約する: lefthook の成否の要約（または lefthook が使えなかった旨）と、`make ai-go-fmt` が変更を生んだかどうか。lefthook が落としたコマンドを名指しで報告する —— 「検証が通りました」とだけ書くと、何が通ったのかが消える。
5. `lefthook run pre-commit --force` が 0 でない終了コードで終わったら（どれかのコマンドが失敗したら）、（lefthook の要約から）失敗したコマンドを報告して止まる。commit を巻き戻さない —— 失敗は情報であり、修正の commit を足すか amend するかはユーザーが決める。ユーザーへ明示して伝える。

   ```txt
   検証で失敗があります。push 前に修正してください。
   失敗したコマンド: <lefthook が ❌ を出したコマンド名>
   ```

6. lefthook が通り、`make ai-go-fmt` が変更を生まなかったら、手順 7 へ進む。

> このリポジトリの `pre-commit` のコマンドはリポジトリ全体に効く `make` の target なので、`--force`（空の、あるいは `{all_files}` の集合を渡す）でも正しく走る。今後のコマンドが `{staged_files}` のテンプレートに頼るなら、ここを見直す —— `--force` はそれにファイルを1つも渡さない。

### 検証を飛ばす

ユーザーが `/commit` 自体に `--no-verify` を渡したとき（将来との互換のための flag）、または `.lefthook.yaml` が無いときは、この手順をまるごと飛ばし、手順 7 の報告でそのことを書き留める。既定の振る舞いは検証を走らせることである。

## 手順 7. push の方針と最後の念押し

- **自動で push しない**（`CLAUDE.md` の git の規則に従う）。
- 手順 6 が終わったら（すべての検査が通ったかどうかにかかわらず）、ユーザーへ報告する。雛形は検証の結果で変わる。

  すべての検査が通ったとき:

  ```txt
  N 件のコミットを作成し、検証コマンドも全て成功しました。
  プッシュは手動で実行してください: `git push`
  ```

  いくつかの検査が失敗したとき:

  ```txt
  N 件のコミットを作成しましたが、Step 6 の検証で失敗があります。
  失敗内容を修正してから push してください。
  ```

  検証を飛ばしたとき（`.lefthook.yaml` が無い、または明示の飛ばし）:

  ```txt
  N 件のコミットを作成しました（検証はスキップしました）。
  push 前に手動で動作確認してください。
  ```

- 既存の PR のブランチで作業しているときは、`CLAUDE.md` に従い、push の前に訊く:
  「変更はローカルにコミット済みです。これらの変更をプルリクエストにプッシュしますか？」

## 制約（要約）

- ❌ 保護ブランチ（`.github/settings/rulesets/common.json` の include が持つ一覧）への直接の commit
- ❌ `git push` / `git push --force` / `git reset --hard` / `git checkout --` / `git clean -f` の自動実行
- ❌ `--no-gpg-sign` / `--amend`
- ❌ `git add -A` / `git add .` / `git commit -a`（ファイルは常に明示して名指す）
- ❌ 1つの commit に複数の接頭辞を混ぜること
- ❌ `--no-verify` なしの commit（lefthook が N 回走る）
- ✅ 日本語の commit message
- ✅ message は HEREDOC で渡す
- ✅ `Co-Authored-By` の footer
- ✅ このコマンドが作るすべての commit に `--no-verify`
- ✅ 現在のグループのファイルだけを stage する
- ✅ 点検の前に、手順 0 で `make ai-go-fmt` を1回
- ✅ 安全に巻き戻せるよう、手順 1 で `ORIGINAL_HEAD` を取る
- ✅ 手順 1 で、PR が既にマージ済みの現在のブランチを（`gh pr view` で）見つけ、commit の前に base から新しいブランチを切ることを勧める（`gh` が使えないときは穏当に退く）
- ✅ 失敗したら、`AskUserQuestion` で `git reset --mixed <ORIGINAL_HEAD>` を提案する
- ✅ 手順 6 は `lefthook run pre-commit --force` と `make ai-go-fmt` で pre-commit の hook 全体を走らせる
- ✅ 手順 6 では `lefthook run pre-commit` に常に `--force` を渡す —— 無いと、commit 後の clean なツリーに対して lefthook はどのコマンドも飛ばす

## 確認の一覧

完了を報告する前に確かめる。

- [ ] 手順 0 で `make ai-go-fmt` が成功した
- [ ] どの commit よりも前に `ORIGINAL_HEAD` を取った
- [ ] commit は保護されていないブランチで作った
- [ ] 現在のブランチの PR が既にマージ済みかを確かめた。そうなら新しいブランチを切ることを勧めた（そしてユーザーの選択に従って動いた）
- [ ] リポジトリは merge・rebase・cherry-pick の途中ではなかった
- [ ] ユーザーが分け方の提案を承認した（`--dry-run` を除く）
- [ ] lefthook の飛ばしの告知を、動的なコマンドの一覧とともにユーザーへ示した
- [ ] 各 commit の接頭辞は1つである
- [ ] 各 commit message は日本語で、`Co-Authored-By` の footer を含む
- [ ] 各 commit は `--no-verify` を使い、HEREDOC で渡した
- [ ] `git add` はファイルを明示して名指した（`-A` / `.` なし）
- [ ] 生成物を、その元の変更と同じ commit に置いた
- [ ] 手順 6 の検証で `lefthook run pre-commit --force` と `make ai-go-fmt` を走らせた（lefthook / `.lefthook.yaml` が使えないときは `make ai-go-fmt` に退いた）
- [ ] 検証の結果（OK / FAIL / 変更なし）をユーザーへ示した
- [ ] 自動の push はしていない
