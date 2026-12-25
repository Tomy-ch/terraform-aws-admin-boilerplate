> このファイルは `SKILL.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。スキル（役）としては読み込まれません。

# リリースノートの作成手順

このスキルは、指定した `origin` の git タグから現在の `HEAD` までの変更をまとめた日本語のリリースノートを作り、`.github/release/<NEW_VERSION>.md` へ書き出す作業の手順を定める。

**このファイルは説明書ではなく契約である。** `scripts/release/release` がタグを打つとき
`git tag -a <v> -F .github/release/<v>.md` で本文として読み、`gh release create --notes-file` で
GitHub Release の本文にもする（`scripts/release/release/main.go` の `notePath` / `tagSteps`）。
**無ければタグが打てない。**

形と文体の見本は `.github/release/` の既存のノートである。1件も無ければ、この回のノートが以後の見本になる。

## 最初の段: 比較元のタグと新しい版を確かめる

このスキルは、**起動の直後に必ず `AskUserQuestion` を呼び**、次の2つの値をこの順に確かめる。スキルの引数や直近のメッセージから値を黙って採らない —— 設定の誤りを防ぐため、明示の確認を要する。

### 1. 比較元のタグ（FROM）

1. `git fetch --tags --prune origin` を実行し、手元のタグの ref を最新にする。
2. `origin` から直近の SemVer のタグを集める。

    ```sh
    git ls-remote --tags origin | awk -F/ '{print $NF}' | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | sort -V | tail -5
    ```

3. `AskUserQuestion` を呼ぶ。
    - 質問: "比較元 (FROM) の origin タグを指定してください。"
    - 直近の3つのタグを選択肢にし、古いタグのために「その他」を添える。
4. 答えが `^v[0-9]+\.[0-9]+\.[0-9]+$` に一致し、`git rev-parse <FROM>^{commit}` が成功することを確かめる。それを `<FROM_TAG>` とする。

**タグが1つも無いとき（初回のリリース）**は、上の 3-4 の代わりに `origin/production` を比較元の
候補として出す。タグは `production` の先頭に打つので（`scripts/release/release` の `tagSteps`）、まだ
一度もリリースしていない `production` の先頭が「前回のリリース」に当たる。選ばれた ref を
`<FROM_TAG>` として以下を読み替え、概要に「初回のリリースで、比較元は `production` の
`<短い SHA>`」と書く。`<NEW_VERSION>` は既存のタグからの加算ができないので、ブランチ由来の候補を
推奨にする。初回のタグの打ち方は、`scripts/README.md` の release の行が持つ。

### 2. 新しい版（NEW_VERSION）

1. `<FROM_TAG>` から patch / minor / major の候補を出す（単純な加算でよい。版の計算だけを行う
   CLI はこのリポジトリに無い —— `scripts/release/release` は計算と**タグ打ちまで**を一体で持っており、
   ここで呼ぶと取り消しの効かない手順へ入る）。
2. 現在のブランチからも候補を拾う（`git rev-parse --abbrev-ref HEAD`）。
   `release/vX.Y.Z` に一致するなら、**その版がこのノートの宛先である蓋然性が高い** ——
   リリース線の名前と、そこで打つタグは同じ版を指すため。
3. `AskUserQuestion` を呼ぶ。
    - 質問: "新しいリリースのバージョン (NEW_VERSION) を指定してください。"
    - 選択肢: patch / minor / major の候補と、ブランチ由来の候補。
4. 答えが `^v[0-9]+\.[0-9]+\.[0-9]+$` に一致することを確かめる。それを `<NEW_VERSION>` とする。

2つの値が確かまるまで、git の履歴を読まず、差分を取らず、どのファイルも書かない。

## 前提

- `<FROM_TAG>` が `origin` に在り、`HEAD` から辿れる。
- 作業ツリーは汚れていてよいが、リリースノートに載るのは commit 済みの変更（`<FROM_TAG>` から `HEAD` までのもの）だけである。`git status --porcelain` が空でなければ、書く前に一度だけユーザーへ伝える。
- 生成したファイルを commit するとき、保護ブランチの上で直接作業しない（AGENTS.md の Git 規約を見る）。保護の集合は `.github/settings/rulesets/common.json` の `conditions.ref_name.include` で、`.github/settings/branches.json` から生成される。git の状態を*読む*ためには現在のブランチをそのまま使うが、保護ブランチの上に居るなら、適切な feature ブランチで commit するようユーザーへ伝える。

## 変更してよい範囲

このスキルの起動が、`.github/` の編集の指示に当たる（`AGENTS.md` *スキルの起動による指示*）。**作成してよいのは次だけ**である。

- `.github/release/<NEW_VERSION>.md`（新規のファイルだけ）

次はスキルの実行中も保護されたままである。

- `AGENTS.md` / `CLAUDE.md`
- `.github/release/` の既存のリリースノート（このスキルは既存のファイルを変更も上書きもしない —— `.github/release/<NEW_VERSION>.md` が既に在れば、止まってユーザーに訊く）
- 生成物 —— terraform-docs の生成区間、`.terraform.lock.hcl`、`make *-apply` が書くインラインブロック
- `.github/release/` の外のすべて

## 実行の手順

`<FROM_TAG>` と `<NEW_VERSION>` が確かまったら、次を実行する。

### 1. 守り: 出力のファイルが無い

```sh
test ! -e .github/release/<NEW_VERSION>.md
```

ファイルが既に在れば、止まってどう進めるかをユーザーに訊く（黙って上書きしない）。

### 2. 差分のメタデータを集める

`<FROM_TAG>..HEAD` から次を集める。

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

個々の commit の文脈をより詳しく見たいときは、次も使える。

```sh
git log --no-merges --pretty=format:'%h%n%s%n%b%n---' <FROM_TAG>..HEAD
```

完了として閉じた issue を集める（「対応した issue」の節に使う）。範囲は `<FROM_TAG>` の commit の
日時より後に閉じたもので、初回のリリースなら閉じたものすべてである。`not planned` で閉じたものは
入れない。

```sh
export SINCE=$(git log -1 --format=%ct <FROM_TAG>)
gh issue list --state closed --limit 500 --json number,title,stateReason,closedAt,labels \
  --jq '.[] | select(.stateReason=="COMPLETED" and (.closedAt|fromdateiso8601) > (env.SINCE|tonumber))
        | "\(.number)\t\([.labels[].name]|join(","))\t\(.title)"'
```

CI などが定期に起票する報告の issue（例: Tool Version Report）は、対応した作業ではないので除き、
除いたことを節の冒頭に書く。

### 3. commit を分類する

merge でない各 commit の件名を見て、区分へ振り分ける。このリポジトリで使う英語と日本語風の接頭辞（`Feat:`、`Fix:`、`Refactor:`、`Docs:`、`Chore:`、`Test:` など）のどちらにも合わせる。

| 区分 | 出力の節 |
| --- | --- |
| Feat / Feature | `### 新機能・改善` |
| Refactor / Perf / Chore（実装に影響するもの） | `### 新機能・改善`（下位の箇条として） |
| Fix / Bugfix | `## 不具合修正` |
| Docs | `### 新機能・改善` → `#### ドキュメント整備` |
| Test / CI / Build | `### 新機能・改善` → `#### 開発ツールチェーンの同期` または `#### その他の改善` |

区分が曖昧なときは、手順 2 で得た変更のファイルのパスを見て範囲を推し量る。

| 触れた場所 | 読者にとっての意味 |
| --- | --- |
| `usecases/` / `modules/` / `env/` | 公開契約の変更。**利用者に最も影響する** |
| `docs/adr/` | 決定の追加・変更（形は ADR-0001 決定2）。**規範が変わった** |
| `scripts/` / `.makefiles/` | 運用機構。検査の増減はここに出る |
| `.github/workflows/` / `.github/settings/` | CI と保護設定。必須検査が増減したなら明記する |
| `docker/` / `mise.toml` | 実行環境と道具の版 |
| `.claude/` | エージェントの設定。利用者の運用には影響しない |

### 4. リリースノートを書く

`.github/release/<NEW_VERSION>.md` を**日本語**で書く。最上位の構造は次のとおりでなければならない。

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

中身の規則:

- **commit の件名をそのまま貼らない。** 人が読める日本語の文にまとめる。
- **時系列ではなく主題でまとめる。**
- 読者が変更の場所を見つける助けになるなら、**具体的なファイルのパスや部品の名前を示す**（例: `scripts/toolchain/versions/`、`.github/settings/checks.json`）。
- **範囲について正直である。** 中身の無い節（例: 不具合修正が無い）は、項目をこしらえず `- 該当なし` と書く。
- **既存のノートがあれば、その文体に合わせる。** 無いなら、この回が見本になる。
- **本文は 100 行程度に収める。「対応した issue」の節はこの行数に数えない。** 読者がリリースの
  全体像を一度に読める長さに保つためで、issue の一覧は件数に比例して伸びる参照の置き場である。
  超えるなら、節を増やすより主題をまとめて粒度を上げる。数え方:

  ```sh
  awk '/^## 対応した issue/{skip=1;next} /^## /{skip=0} !skip' .github/release/<NEW_VERSION>.md | wc -l
  ```

- **「対応した issue」の一覧は issue ごとに1行**にし、説明を足さない。説明は本文の各節が持つ。
  主題ごとに見出しで分け、本文の節の分け方と揃える。
- **「不具合修正」はリリース済みの版に対する修正を書く。** リリースする前の開発中に見つけて直した
  不具合は「対応した issue」に載せ、「不具合修正」からはそこを指す。

### 5. 書く前に下見を見せる

`Write` を呼ぶ前に、書こうとしている内容をユーザーへ見せ（そのまま示すか、短い要約とファイルのパスで示す）、最後の `AskUserQuestion` を1回呼んで確かめる。

- 質問: "この内容で `.github/release/<NEW_VERSION>.md` に書き出してよいですか？"
- 選択肢: "書き出す" / "修正したい箇所を指摘する"

ユーザーが確かめてから `Write` へ進む。

### 6. Markdown Lint で確かめる

書いた後に、次を実行する。

```sh
make ai-md-fix
make ai-md-lint
```

`make md-fix` はリポジトリ全体に `markdownlint-cli2 --fix` を掛け、よくある問題（見出し・箇条・コードブロックの前後の空行、行末の空白、ファイル末尾の改行など）を自動で直す。続いて `make md-lint` が、結果が `.markdownlint-cli2.yaml` に照らして違反の無いことを確かめる。

`make ai-md-lint` が違反を残して報告したら:

1. lint の出力を読む。
2. 違反を手で直す（自動の修正では解けない規則。例: 見出しの階層、見出しの重複、裸の URL）。
3. 違反が無くなるまで、`make ai-md-fix`、続いて `make ai-md-lint` を再実行する。

`make ai-md-lint` が違反なしで終わるまで、スキルの完了を報告しない。

`make md-fix` はリポジトリ全体に掛かるので、このリリースノートと関係の無い Markdown のファイルを変えることがある。完了を報告するとき、そうしたファイルを挙げ、ユーザーが広がった変更の全体を見直せるようにする。

### 7. 最後の確かめ

書いて lint を通した後に:

- ファイルが `.github/release/<NEW_VERSION>.md` に在ることを確かめる。
- ファイルを stage・commit・push しない。ファイルを作ったことをユーザーへ伝え、git の操作は AGENTS.md の規則に従ってユーザーに委ねる。

## 確認の一覧

完了を報告する前に、次を確かめる。

- [ ] `<FROM_TAG>` を `AskUserQuestion` でユーザーと確かめ、`origin` に在ることを確かめた
- [ ] `<NEW_VERSION>` を `AskUserQuestion` でユーザーと確かめ、SemVer に照らして確かめた
- [ ] `.github/release/<NEW_VERSION>.md` がまだ無い
- [ ] 差分のメタデータ（commit の数・ファイルの数・増減の行数）を `git` から集めた
- [ ] commit を上の節へ分類した
- [ ] リリースノートを日本語で、決まった形に合わせて書いた
- [ ] 「対応した issue」を除いた本文が 100 行程度（上の `awk` で数えた行数を報告する）
- [ ] 完了として閉じた issue を集め、除いたもの（定期の報告など）を節の冒頭に書いた
- [ ] 下見をユーザーが確かめた
- [ ] `.github/release/<NEW_VERSION>.md` を書いた
- [ ] `make ai-md-lint` が違反なしで終わる
- [ ] git の操作をしていないことをユーザーへ伝えた

## 補足

- ファイルの中の言語は、ユーザーとのやり取りの言語にかかわらず、日本語でなければならない（`CLAUDE.md` の言語の規則による）。
- このスキルは amend・force push・タグ打ち・push をしない。git の操作はユーザーの責任のままである。
