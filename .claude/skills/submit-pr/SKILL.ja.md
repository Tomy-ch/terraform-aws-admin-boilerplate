> このファイルは `SKILL.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。スキル（役）としては読み込まれません。

# Submit PR

このスキルは、現在のブランチを `origin` へ push し、それに対する GitHub の pull request が在る状態にする。2つの場合を自動で扱う。

- **作成**: 現在のブランチに PR が無い → push し（upstream が無ければ `-u` を付ける）、新しい PR を開く。
- **更新**: 開いた PR が既に在る → ユーザーに確かめてから push する（PR の差分は自動で更新される）。

PR の本文は `.github/pull_request_template.md` から埋める。このスキルは決して自動で push せず、既存の PR の title / body を決して上書きせず、決して force push しない。

## 前提条件

- `gh` CLI が入っていて認証されている（`gh auth status` が成功する）。
- 現在のブランチが保護ブランチでない（判定は手順 0）。
- 作業ツリーが clean である。未コミットの変更があれば、スキルは中止し、先に `/commit` を走らせるよう勧める。

## 手順 0. 事前の確認

並列に走らせる。

```sh
git rev-parse --abbrev-ref HEAD                          # current branch
git status --porcelain                                   # working-tree state
git rev-parse --verify '@{u}' 2>/dev/null                # upstream existence
git log '@{u}'..HEAD --oneline 2>/dev/null               # unpushed commits (if upstream)
gh auth status
```

次のいずれかに当たるなら中止する。

- ブランチが保護ブランチである → feature ブランチへ切り替えるよう伝える。
- `git status --porcelain` が空でない → 先に `/commit` を走らせる（または stash する）よう伝える。
- `gh auth status` が失敗する → `gh auth login` を走らせるよう伝える。

**保護対象のパターンを写さない**（ADR-0603 決定1-3、`AGENTS.md` *Git 規約*）。単一の宣言は
`.github/settings/branches.json` で、共通の ruleset（`.github/settings/rulesets/common.json`）の include は
そこから生成され、保護対象の全集合と一致することを `make repo-settings-check` が見る。glob を組み直さずに済む生成側を読む:

```sh
git rev-parse --abbrev-ref HEAD
jq -r '.conditions.ref_name.include[]' .github/settings/rulesets/common.json
```

現在のブランチが、その一覧のいずれか（`refs/heads/` を外し、`**/*` を glob として読む）に
当たるなら保護ブランチである。

手順 2 へ進むときの、有効な4つの作業状態:

| upstream | push していない commit | 意味 |
| --- | --- | --- |
| 無し | n/a | 初回の push の場合 |
| 有り | > 0 | 2回目以降の push の場合 |
| 有り | 0 | push するものは無い。PR はまだ作る必要があるかもしれない |
| 有り | 0 + PR が開いている | することは無い（手順 2 で扱う） |

### 手順 1. push の前の手元のレビューのゲート（確認）

事前の確認の中止を通った直後 —— **何かを組み立てる前、push する前** —— に、push の前にどのレビューを走らせるかを訊く。変更が手元を離れる前にレビューすることが要点である: 実装者とは別のモデルで手元の差分を点検し、mock したテストが見逃す隙間（auth / IDOR、DI / SQL、共有スキーマの伝播）を捕まえる。

**両方を明示して名指す。** `AGENTS.md` の Review Phase Protocol は各スキルに1つの主題を与える —— `/impl-review` は変更、`/test-review` はテスト —— そしてどちらも、もう片方を走らせることを申し出ない。だからこの問いが、両方が一度に見える唯一の場所であり、片方だけを並べると、ここを通るすべての流れからもう片方が黙って落ちる。どちらも自動で走らせない。

**`/settle-comments` は意図してこの一覧に無い。** 見返りを見積もるレビューではなく、実装の最後の手順として無条件に走る。チェックボックスとして差し出すと、それを飛ばす道があるかのように読める。変更が3つの状態のどれにあるかを述べる。

| 状態 | すること |
| --- | --- |
| 走った | 進み、そう述べる |
| 走っていない | **ユーザーをそこへ戻す。** 変更は未レビューというより未完成であり、ここで差し出すものはどれもその代わりにならない |
| 監査する対象が無い | そう述べて、進む |

**3つ目の状態は狭い。** 変更が、監査するコメントの在庫を持たないファイル —— スキルの `SKILL.md`、`docs/**` の下の散文、PR のテンプレート —— にしか触れていないことを意味する。「この変更はコメントを足していない」という意味では**ない**: `/settle-comments` は変更が触れたすべてのファイルのコメントの在庫全体を監査するので、コメントを足さずにコードを編集する変更にも監査する対象がある。2つ目が真なのに3つ目を主張することが、この手順が黙って走らなくなる道である。

同じ protocol に従い、**訊く前に各スキルの見返りを見積もる** —— 変更がどの層に触れたか、テストがそもそも動いたか、この回で先に走ったスキルが既に何を覆ったか —— そして、どれが見返りを生むと見込み、どれが何も返さないと見込むかを述べる。値札の無いチェックボックスを渡すことが、この protocol が名指す失敗である。

`AskUserQuestion`:

- 質問: 「push 前にどのレビューを実行しますか？（それぞれの見込みを添えて提示すること）」
- 選択肢（複数選択。各々にこの回の見積もりとその理由を添える）:
  - 「`/impl-review`（変更そのもの — 実装者とは別モデルの独立・敵対レビュー）」
  - 「`/test-review`（テスト — 分岐 × 意味の網羅とシンボル網羅）」
  - 「実行済み / 不要（このまま進める）」 —— 手順 2 へ続く。
  - 「キャンセル」 —— 中止する。

どれかのレビューを選んだら submit-pr をキャンセルし、並べた順にそれらを走らせるようユーザーを案内する。

**どのレビューが選ばれても、submit-pr をキャンセルしてレビューへ案内する —— レビューのスキルをその場で連鎖させず、この回を再開しようとしない。** 次を表示する。

> submit-pr をキャンセルします。選択したレビュー（<選ばれたスキル名を列挙>）を実行し、指摘を修正してから `/commit` で確定し、改めて `/submit-pr` を実行してください。（clean tree でないと push できないため、レビュー修正の commit を先に済ませる必要があります。次回はこの Step 1 で「実行済み」を選べばそのまま進みます。）

一時停止と再開ではなく、きれいにキャンセルする理由: 手元のレビューはふつう修正を生み、それは submit-pr がそもそも走れるようになる*前に* commit しなければならない（手順 0 の clean tree の前提条件と、手順 6 の push）。作業ツリーはどのみち変わるので、「再開」するものは無い —— 修正を commit した後の次の `/submit-pr` は、新しく安い回で、そのまま流れ切る。（その場で連鎖させず）案内することで、submit-pr は自分が持つべきでないレビュー・修正・commit のループを抱えずに済む。

**変更の種類による深さ** —— 勧めの強さを差分が触れるものに合わせる（同じ合わせ方が手順 9 の PR の後のレビューも動かす）。

- **振る舞いに影響するコード**（`usecases/**` / `modules/**` / `env/**` の `.tf`、`scripts/**` の `.go`、`.github/` 配下の宣言）→ 既定でレビューを勧める。
- **文書・道具が主の変更**（`docs/**`、`*.md`、`.claude/**`、`AGENTS.md`、CI の設定 —— 本番の振る舞いは変わらない）→ 見返りが低いことを添え、ユーザーがすぐ断れるようにする。それでも訊く。

既定の勧めは差分の主な性質（変わったパス / commit の接頭辞）から判断するが、常にユーザーの選択が勝つ。

## 手順 2. 既存の PR とベースブランチの検出

```sh
gh pr view --json number,state,baseRefName,headRefName,url,title,body 2>/dev/null
make -s base-branch
```

結果で分岐する。

- **PR が在り、state が `OPEN`** →「更新」の道。ベースブランチは決まっている（結果の `baseRefName`）。PR 自身の base は、その pull request が既にマージしようとしている先であり、何もそれを解決し直してはならない。
- **PR が在るが、state が `MERGED` / `CLOSED`** → `AskUserQuestion` でユーザーに訊く。
  - 質問: 「このブランチには `<state>` 状態の PR #N があります。新規 PR を作成しますか？」
  - 選択肢: 「新規 PR を作成する」 / 「キャンセル」
- **PR が無い** →「作成」の道。base は `make base-branch` が解決するブランチ —— `origin` の生きた状態から読んだ最新のリリース線 —— である。`gh repo view --json defaultBranchRef` を使わない —— GitHub の既定のブランチは有効なリリース線より遅れ、それに向けて開いた PR は1世代古い base を狙う。

`make base-branch` が失敗したら、base を推測せずに止まって報告する。誤ったブランチに向けて pull request を開くことは、ユーザーが PR を編集して取り消せるものではない。

「作成」の道では、解決した base を `AskUserQuestion` で確かめる —— backport や意図した hotfix の宛先は、resolver が知りえない場合である。

- 質問: 「ベースブランチをこれで作成しますか？」
- 選択肢: 「`<resolved-base>` を使う」 / 「別のブランチを指定する」

早く抜ける特別な場合:

- push していない commit が 0 の「更新」の道 → push するものが無いと伝えて止まる。既存の PR の URL を表示する。
- push していない commit が 0 だが remote のブランチが在る「作成」の道 → 手順 3 へ続く（既に remote に在るものに対して PR を作る）。

## 手順 3. 文脈を集め、テンプレートを読む

title と body を組み立てるのに要る入力を集める。`<base>` は手順 2 で決めたベースブランチである。

```sh
git log <base>..HEAD --pretty=format:'%h %s'                # commit titles
git log <base>..HEAD --pretty=format:'%h%n%s%n%b%n---'      # commit titles + bodies
git diff <base>...HEAD --shortstat                          # diff summary
git diff <base>...HEAD --name-only                          # changed files
```

`.github/pull_request_template.md` を読み、その `#` / `##` の見出しを、その順で body の節として使う。各節の HTML コメントがそこに何を入れるかを述べている。読んでから外す。

テンプレートが無ければ、止まって報告する。代わりの構成を作らない。手順 4 はいくつかの
節を名指し、その中身の出どころを述べている —— **手順 4 が名指す節がテンプレートに無ければ、止まって
食い違いを報告する**。それを書くことも落とすこともしない。この照合だけが、テンプレートの節名が変わった
ことを知らせる。

## 手順 4. title と body を組み立てる

### title

- 最も重要な変更から導く。commit が1つの PR → その commit の title を使う（先頭の `<Prefix>:` は冗長なときだけ外す）。commit が複数の PR → 全体の意図を日本語で要約する。
- 70 文字以内。
- ブランチ名に issue の番号が埋め込まれていれば（`feature/1234-...`、`bugfix/5678-...`）、title に `#1234` を自然に含める。
- 「更新」の道: ユーザーが明示して変更を頼まない限り、既存の PR の title を変えない。

### body

テンプレートのすべての節を、その HTML コメントに従って日本語で埋める。節が、コメントの名指さない出どころを要するときは、次を使う。

- **概要**: PR の意図を要約する1〜3文。commit message を主な出どころにする。
- **変更内容**: 領域ごとにまとめた箇条書き（ユースケース / 運用機構 / CI / 宣言 / テスト / ドキュメント など）。変わったファイルと commit の title を引く。意味のある形でまとめる —— 素のファイルの一覧を貼らない。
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

   これは比べるためだけに読む。base を選ぶのは手順 2 であり、既定のブランチは base の解決に使わない。
   線の切り替えの間、backport、デプロイブランチ宛ての PR で、2つは食い違う。
5. **本文へ書く。**

   | 判定 | 既定のブランチ宛て | それ以外の base |
   | --- | --- | --- |
   | 完了 | 本文の末尾に `Closes #N` | `#N を満たす` と書き、キーワードを書かない。Development の手の紐付けと、merge の後に手で閉じることが要る（手順 7） |
   | 一部 | `#N の一部`。残る項目を書く | 同じ |
   | 保留 | `#N の一部`。保留の理由と、何がそろえば完了かを書く | 同じ |

## 手順 5. ユーザーに確かめる

push の前の impl-review の判断は**手順 1**（Phase 0）で既に済んでいる —— ここで訊き直さない。

解決した title、ベースブランチ、push のコマンド、body の全文を表示する。

起点の issue があれば、次も並べる（手順 4 の *起点の issue と閉じるキーワード*）。承認はこれを含めたものとして得る。
単独で走らせたとき（呼び手が居ないとき）は、手順 8 で照合の結果を PR のコメントに残すことも示し、この承認に含める。
update path で本文を変えないときは、既存の本文にあるキーワードを読んで示す —— 本文は作り直さないが、
残っているキーワードは merge で効く。キーワードが要るのは、issue が `OPEN`・判定が完了・base が既定のブランチの
3つがそろうときだけである。既存の本文がそれと食い違っていれば（要らないのに `Closes #N` が在る、要るのに無い）、足すか外すかを具体的な行で示し、本文の編集の承認を別に得る。承認されたら手順 7 で
本文を直してから照らす。承認されなければ未解決として報告し、解くまで merge へ進めないことを添える。

```text
起点の issue: <issue の URL>（判定: 完了 / 一部 / 保留。根拠: <満たした項目・残る項目>）
閉じるキーワード: <書く / 書かない>（base: <base>、既定のブランチ: <default>）
merge で自動で閉じるか: <閉じる / 閉じない>
手の作業: <なし / Development の欄で紐付ける・merge の後に手で閉じる>
```

### 作成の道

`AskUserQuestion`:

- 質問: 「以下の内容で PR を作成しますか？」
- 選択肢:
  - 「この内容で作成する」
  - 「draft で作成する」
  - 「title / body を修正したい」
  - 「キャンセル」

ユーザーが「title / body を修正したい」を選んだら、自由記述の意見を集め、該当する節を作り直し、確かめ直す。

### 更新の道

push していない commit の一覧と差分の要約を表示する。そのうえで、`CLAUDE.md` が求める文言で訊く。

- 質問: 「変更はローカルにコミット済みです。これらの変更をプルリクエストにプッシュしますか？」
- 選択肢: 「push する」 / 「キャンセル」

## 手順 6. push

```sh
# First push (no upstream)
git push -u origin <branch>

# Subsequent push
git push
```

`origin/release/*` から切ったブランチ（`commit` のマージ済みの PR からの立て直しの流れ）は、upstream がその**保護された** base を指しているので、素の `git push` は保護ブランチを狙う。初回の push は常に明示の refspec `git push -u origin <branch>` で行い、upstream を feature ブランチへ向け直す。その後でだけ、素の `git push` が安全になる。

ユーザーが明示して頼まない限り、`--force` も `--force-with-lease` も決して使わない。

push が失敗したら（non-fast-forward、権限の拒否、ネットワークのエラーなど）、エラーをそのままユーザーへ報告して止まる。自動で回復しようとしない。

### pre-push が見るのは秘密の混入だけである

`pre-push` は `make secret-scan` と `make trufflehog-scan` だけを走らせる（`.lefthook.yaml`）。**重いゲートはここを通らない。**
それらは `pre-commit` と CI が持つので、push は「最後の検査」ではない。

混入を検出した場合の第一手は当該資格情報の**失効**であり、履歴からの除去ではない
（[ADR-0302](../../../docs/adr/0302-secret-leak-detection.md) 決定4）。push 済みであれば、
履歴を書き換えても漏洩の事実は取り消せない。

push した時点では CI がまだ何も言っていない。**手順 8 の報告で「検証済み」と書かないこと** ——
検査が何と言ったかは、その run が出すまで分からない。

## 手順 7. PR を作成または更新する

### PR を作成する

```sh
gh pr create \
  --base "<base-branch>" \
  --title "<title>" \
  --body "$(cat <<'EOF'
<body>
EOF
)" [--draft]
```

### PR を更新する

手順 6 の push が PR の差分を既に更新している。既定では PR の title にも body にも触れない。

ユーザーがそれらの更新を明示して頼んだとき、または手順 5 が本文のキーワードの修正を別に承認したときだけ、下の照合の前にそれを走らせる。キーワードの修正だけが承認されたときは、既存の本文に承認された行の追加・削除だけを当てる:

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

起点の issue の URL（手順 4 で読んだ `url`）と、文字列として一致するかで判定する。手順 4 で issue が既に
`CLOSED` だったときは照らさず、その状態を報告に書く（キーワードも手の close も要らない）。以下は `OPEN` のときである。

| 判定 × base | 期待 | 照合の後の扱い |
| --- | --- | --- |
| 完了・既定のブランチ | URL が出る | 出なければ未完了として報告する（PR と issue の URL を添える）。本文のキーワードの綴りと base を見直す |
| 完了・それ以外 | キーワードからは出ない | URL が出ていれば一致として記録する。出ていなければ、Development の欄の紐付けを人へ頼む —— web の画面からしかできず、書き込み権限の人が行う。PR と issue の URL を添える。紐付けたと聞いたら読み直し、それでも出なければ「画面で紐付けを確かめた / CLI では一致を確かめられず」と分けて書く。どちらでも、既定のブランチ以外への merge では閉じないので、merge の後に手で閉じる必要を報告する |
| 一部・保留・既定のブランチ | URL が出ない | 出たら、merge で起点の issue が閉じるおそれがある。本文のキーワードと Development の欄を見直して外すまで、未完了として扱う |
| 一部・保留・それ以外 | URL が出ない | 出たら、merge では閉じないが、完了の紐付けとして読まれる。どこから来たかを調べ、外すまで未完了として扱う |

設定や照合が、接続・権限の都合でできなかったときは、その事実と PR・issue の URL を添えて**未完了**と報告する。
確かめられなかったものを「紐付けた」と書かない。

## 手順 8. 報告

PR の URL と短い要約を日本語で表示する。**CI の結果を `gh pr checks --watch` で待ち、
その判定をこの報告に含める。** 落ちたものがあれば、失敗したステップのログから読んで報告する
（`AGENTS.md` *使うコマンド*）—— 実行全体のログを引くと、失敗と無関係な出力が大量に混じる。
**検査が落ちている Pull Request を「検証済み」と書かない**（merge の可否は実環境への適用の可否と
同義である。[ADR-0601](../../../docs/adr/0601-change-delivery-path.md) 決定10）。

作成の道では:

```text
PR を作成しました: <url>
ベース: <base-branch>
タイトル: <title>
コミット数: N
起点の issue: <URL>（判定。closingIssuesReferences の照合: 一致 / 不一致 / 未確認 / 省略（CLOSED）。残る手の作業）
CI: <gh pr checks の最終結果。落ちたものがあればその名前>
```

起点の issue が無ければ、`起点の issue:` の行を「なし」と書く。手順 5 でキーワードの修正が承認されなかったときは、
未解決の行と、解くまで merge へ進めないことをこの行に書く。

**照合の結果を残す。** 呼び手（`impl-issue`）が居れば、この行を呼び手の作業記録（run record）へ渡す。起点の issue があって単独で
走らせたときは、この行を PR のコメントとして1つ投稿する —— 手順 5 の承認はこの投稿を含む。手の紐付けの後に
読み直したら、その最終の結果も同じ場所へ足す。

更新の道では:

```text
PR を更新しました: <url>
追加コミット数: N
起点の issue: <URL>（判定。closingIssuesReferences の照合: 一致 / 不一致 / 未確認 / 省略（CLOSED）。残る手の作業）
CI: <gh pr checks の最終結果。落ちたものがあればその名前>
```

## 手順 9. PR の後のレビュー（確認）

PR の URL を報告した後、**レビューを走らせるかを常にユーザーに訊く** —— これを飛ばさず、自動でも走らせない。

**手順 1 が同じ2つのスキルについて既に訊いているので、この手順は2度目の問いに見合う理由を要する。** 変わったことは1つで、それで十分である: **`/impl-review` がいまは投稿できる。** その手順 6 は、生き残った CONFIRMED / PLAUSIBLE のそれぞれを `path:line` に結びついたインラインのレビューコメントに変え、**開いた PR が無ければそれをまるごと飛ばす** —— push の前のレビューは手元の報告を表示することしかできないが、ここでは指摘を、PR の次の読み手が見る場所に残す。

`/test-review` は PR が在ることから何も得ないが、それでも並べる —— Review Phase Protocol のもとで `/impl-review` と対等であり、**どちらのスキルももう片方を示さない**ので、ここで落とすことが、それが抜け落ちる唯一の道である。

**`.claude/skills/` に在るスキルだけを名指す。** /code-review と /code-review ultra は Claude Code CLI の組み込みであり、このリポジトリのスキルではない。この手順はリポジトリ自身のレビュアーを差し出す。CLI の機能はユーザーが自分で手に取るものであり、ここに並べると、リポジトリのものでないコマンドがその中に混じった。

`AskUserQuestion` を使う。

- 質問: 「PR を作成/更新しました。レビューを実行しますか？（それぞれの見込みを添えて提示すること）」
- 選択肢:
  - 「`/impl-review`（変更そのもの — 指摘を PR へインラインで投稿できる）」
  - 「`/test-review`（テスト — 分岐 × 意味の網羅とシンボル網羅）」
  - 「レビューしない」

手順 1 と同じように、**訊く前に各スキルの見返りを見積もる** —— 変更がどの層に触れたか、テストが動いたか、この回で既に何が走ったか。値札の無いチェックボックスを渡すことが、Review Phase Protocol が名指す失敗である。既定の勧めは、手順 1 の**変更の種類による深さ**の指針で合わせる（振る舞いに影響するコード → 既定で勧める。文書・道具が主 → 見返りが低いことを添える）。常にユーザーの選択が勝つ。

**`/settle-comments` もこの一覧に無い。** 手順 1 と同じ3つの状態が当てはまる —— 走った / 走っていない / 監査する対象が無い。どれに当たるかを述べる。黙って通さない。

**どのレビューが既に走り、どの範囲を覆ったかを報告する。** push の前に答えたレビューは、そのとき在った commit を覆った。それに応えて足した commit は、新しい、監査されていない作業である（`AGENTS.md` *レビューへの応答は、それ自体が未レビューである*）。未レビューの範囲 —— `<そのレビューの最後の commit>...HEAD` —— を述べ、2度目の問いを、実際にまだ調べられていないものに対して値付けする。

## 手順 10. この worktree の compose のネットワークを消す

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

## 制約

- ❌ 保護ブランチ（`.github/settings/rulesets/common.json` の include が持つ一覧）への push
- ❌ `git push --force` / `--force-with-lease`（ユーザーの明示の指示があるときだけ）
- ❌ 既存の PR の title や body の自動更新（ユーザーの明示の依頼、または手順 5 で別に承認されたキーワードの修正のときだけ）
- ❌ 作業ツリーに未コミットの変更があるときの push
- ❌ ユーザーの確認なしの PR の作成
- ❌ `CLAUDE.md` が求める文言どおりに確かめ直さずに、既存の PR のブランチへ push すること
- ✅ `.github/pull_request_template.md` を body の骨組みに使う。無ければ止まって報告する
- ✅ 日本語の title と body
- ✅ `gh pr create` / `gh pr edit` を呼ぶときは body を HEREDOC で渡す
- ✅ ブランチ名から issue の番号を見つけ、title / body に示す
- ❌ ブランチ名の番号だけを根拠に `Closes #N` を書く。キーワードは、完成の定義と突き合わせて完了と判定し、base が既定のブランチのときだけ書く
- ✅ 起点の issue が `OPEN` なら、作成・更新の後に `closingIssuesReferences` の URL を起点の issue の URL と照らし、手順 7 の表に従って扱う。照らせなかったものは未完了と報告する

## 確認の一覧

完了を報告する前に確かめる。

- [ ] 現在のブランチは保護ブランチでない
- [ ] (必須) Phase 0 (手順 1) で push 前 `/impl-review` の実行可否を確認した（レビューを選んだら submit-pr はキャンセルし、review→fix→commit→再実行へ案内）
- [ ] push の前に作業ツリーは clean だった
- [ ] `gh auth status` が通った
- [ ] PR のテンプレートを読み、そのすべての節を body で埋めた
- [ ] title と body は日本語である
- [ ] title は 70 文字以内である
- [ ] push の前にユーザーの確認を得た（`CLAUDE.md` に従い、更新の道では必須）
- [ ] 起点の issue があれば、判定（完了 / 一部 / 保留）とキーワードの有無と merge で閉じるかを、承認の内容に含めた
- [ ] 起点の issue があれば、照合の結果（または `CLOSED` の状態）と残る手の作業を報告し、手順 8 の記録先に残した
- [ ] PR の URL をユーザーへ報告した
- [ ] (必須) PR 作成/更新後に PR ベースのレビュー実行可否を確認した（深さは変更種別でスケール）
- [ ] `--force` を使っていない
- [ ] この worktree の compose project のネットワークだけを対象にし、消した・残した（docker の理由つき）・飛ばした・0件のどれかを報告した
