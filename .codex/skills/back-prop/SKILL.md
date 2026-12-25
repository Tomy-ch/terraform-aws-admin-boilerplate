---
name: back-prop
description: >-
  Audit drift across repository layers after changes spanning several layers, before a release or during a periodic sweep (「README とコードのずれを洗って」「宣言が古くなっていないか」). Check declarations such as README prose against the implementation, look for recurring patterns missing from READMEs, and detect skill instructions that duplicate canonical documents. Use sync-readme for README listings, impl-review for a single diff, settle-comments for comment cleanup and interpretation-audit for rechecking official implementation reference records.
---

# 宣言と実装のずれの点検

層をまたいだ drift の検出の統合役である。**読み取り専用の役に層ごとに検出を委任し**、集約したうえで、
項目ごとの承認と書き込みのループを**自分で**回す。

## Contract

| | |
| --- | --- |
| **Owns** | 宣言（README・Contract の表・`AGENTS.md` *現在の配線状態*・スキルの本文）と木のずれの検出、項目ごとの承認、層の README の本文への書き込み |
| **Never** | 実装コードの書き換え / ADR の本文・`AGENTS.md` の書き換え / supported・unsupported の変更 / 承認なしの書き込み / detector に書かせること |
| **Starts when** | 複数の層を触った後、リリースの前、または定期の掃き取り |
| **Stops when** | すべての所見の承認か棄却が終わったとき。ユーザーはいつでも打ち切れる |

## このスキルを使わない場面

- **README の一覧とディスクの構造のずれ** —— `sync-readme`。あちらは「README の一覧が、ディスクに在るものと
  合っているか」を問い、こちらは「README の**記述**が、いま木がしていることを説明できているか」を問う。
  どちらも他方の部分集合ではなく、交わるのは一覧の節だけである。
- **1つの変更のレビュー** —— `$impl-review`。`doc-accuracy` と `declaration-drift` の finder は、その変更が触れた範囲の
  ずれを見る。こちらは変更に依らず層ごとに掃く。
- **コメントの在庫** —— `settle-comments`。
- **`公式実装の参照` の節と公式のいまの言い分の一致** —— `interpretation-audit`。
- **実装コードの修正。** 所見は示す。直すのはユーザーである。

## 形: 並行の detector と、統合役の承認

検出は読み取り専用の [drift-detector](../../agents/drift-detector.toml) へ、範囲内の層ごとに1回ずつ委任する。
並行に委任できるときはまとめて起動する。

detector は所見を理由と選べる手とともに示すだけで、ユーザーに訊かず、書き込まない。承認と書き込みのループは
**ここ**で、集約の後に単一の流れで回る。

**検出の基準は [`.claude/skills/back-prop/prompts/detect-drift.md`](../../../.claude/skills/back-prop/prompts/detect-drift.md) が単独で持つ。** このスキルも役の定義も
基準を書き直さず、どちらもそのファイルを読む。以下にあるのは組み立ての手順だけである。

## Step 0 —— 範囲と種別を確かめる

差分から既定を判定したうえで、2問をまとめて訊き、回答を待つ。

1. 「back-prop の範囲を選んでください」
   - 「変更ファイルのみ（ベースとの diff。触れた層だけ起動）」
   - 「リポジトリ全体（すべての層を起動）」
   - 「特定の層のみ（続けて指定）」
   - 「キャンセル」
2. 「検出する drift の種別を選んでください（複数選択。既定はすべて）」
   - 「(A) 宣言 → 木」 / 「(B) 木 → README の未記載の形」 / 「(C) スキル ↔ 正本の重複」

**(C) は `.tf` に依らない**ので、差分が散文だけでも選ぶ値打ちがある —— 散文だけの変更こそが、スキルの持つ規則の
写しをずらす。

## Step 1 —— 層とファイル一覧を解く

「変更ファイルのみ」のとき:

```sh
BASE=$(gh pr view --json baseRefName -q '.baseRefName' 2>/dev/null || make -s base-branch)
test -n "$BASE" || { echo "ベースブランチを解決できませんでした"; exit 1; }
git diff --name-only "origin/${BASE}...HEAD"
```

既存の pull request の `baseRefName` が優先する —— 報告する drift は、PR が見せている差分の中に在るべきである。
PR が無ければ `make base-branch` が `origin` の実状態から活きたリリース線を解く。`gh repo view --json defaultBranchRef`
は代わりにならない —— GitHub の既定のブランチは1つ前のリリース線を答え続ける。

**ベースが解けなければ、続けずに止める。** 空のファイル一覧は detector を0個起動し、drift を0件と報告する —— それは
綺麗な実行と見分けが付かない。

**層の一覧は実行のたびにディレクトリを列挙して得る。ここに一覧を持たない。** 層は次の形をとる。

| 層 | 範囲 |
| --- | --- |
| `usecases/<名前>` | `usecases/` の直下のディレクトリ1つずつ |
| `modules/<名前>` | `modules/` の直下のディレクトリ1つずつ |
| `env/<env>` | `env/` の直下のディレクトリ1つずつ（`identity/` を含む）。README を持たなければ書き先が無く、所見は報告だけになる |
| `scripts` | `scripts/` 全体。入れ子の README（`scripts/**/README.md`）は、その下のファイルの宣言として扱う |

**調べるコードの範囲と、所見の書き先は別である。** 層はコードの範囲を決めるだけで、書き先は所見が指す正本の README
（無ければ書き先なし）である。

変更ファイルをパスでこれらの層に割り当て、起動する層を決める。各層の `files` には、変わったファイルに加えて、
その層を所有する README と照合に要る正本（README が名指す実装・テスト・ADR など）を入れる。

`AGENTS.md` *現在の配線状態* は、どの層の宣言でもある。「リポジトリ全体」か、`AGENTS.md`・`env/**`・`usecases/**` の
いずれかが範囲に入るときは、(A) の対象として `docs` の起動に含める。

(C) を選んだときは散文のまとまりも解く —— 層の `README.md`、`docs/adr/*.md`、`usecases/*/docs/adr/*.md`、
`.codex/skills/*/SKILL.md` の本文。
「変更ファイルのみ」なら差分と交わらせる。交わりが空でなければ `docs` の detector の起動を1つ足す。リポジトリ全体なら
常に足す。**(C) は `docs` の起動にだけ渡し、層の起動の `categories` から外す** —— 層ごとに渡すと、同じスキルの同じ
写しが層の数だけ所見になる。

差分を対象とする (C) の `docs` の `files` には、変わったファイルと照合する相手の**両側**を入れる。
README・ADR が変わったら、そのパス、ADR 番号（`ADR-<番号>`）、規則の主題の語で `rg` し、言い直しうるスキルの
`SKILL.md` を足す。スキルが変わったら、本文が名指す README・ADR と、同じ主題の語で当たる README・ADR を足す。

**選んだ種別の走査対象が1つも無いときだけ**、その旨を報告して終了する。たとえば `scripts/` の Go だけの変更も、
`scripts/README.md` の記述と照合する対象になる。

## Step 2 —— detector を並行で起動する

範囲内の層ごとと、必要に応じて `docs` について、`.codex/agents/drift-detector.toml` の役に委任する。
並行に委任できるときはまとめて起動し、それぞれに次を渡す。

- `layer` —— 層の名前。散文だけの起動なら `docs`
- `files` —— Step 1 で解いたファイル一覧
- `categories` —— 選ばれた種別の部分集合
- `baseRef` —— ベースブランチ

各 detector の最後のメッセージが、その所見そのものである。層の名前と一緒に集める。

委任できないときは、このセッションで役の指示と共有の基準を読み、同じ手順を層ごとに行う。委任できた場合に比べて
検出の独立性が落ちたことを報告する。承認と書き込みは統合役が単一の流れで行う。

## Step 3 —— 集約する（読み取り専用の中間の確かめ）

所見を層と種別でまとめた1つの日本語の要約にする。**どの判断よりも先に、ユーザーが全体の面を見られるようにする。**

```text
back-prop drift の検出結果（範囲: <X>、種別: <選んだ種別>）

[<層>]  A <n> / B <m> / C <k>（うち報告だけ <r>）
  ...（各所見: 該当・正本・理由・選べる手・書き込みの可否・確度）

所見の合計: <sum>。これから1件ずつ承認か棄却かを確かめます。
```

すべての detector が何も返さなかったときは、**どの層を見たかを述べる。** 範囲を名指さない綺麗な報告は、何も起動
しなかった実行と見分けが付かない。

## Step 4 —— 項目ごとの承認と書き込み（単一の流れ）

所見ごとに、**統合役**が判断を回す。

1. 所見の「書き込みの可否」に従って進める。
   - **統合役が書ける** — 書き込みの範囲に入る README の本文。選択肢を1件ずつユーザーに示し、更新を選んだら 2 へ進む。
   - **引き継ぐ** — スキルの本文（種別 C）。選択肢を1件ずつユーザーに示し、引き継ぎに同意を得たら 3 へ進む。
   - **報告だけ** — 誰の判断かを添えて報告に残す。
2. **README の本文**の変更が承認されたら: 理由を述べ、変更の前と後の下書きを見せ、最後の確かめの後に書く。
3. **スキル**の引き継ぎに同意を得たら、編集対象のパスと変更案（前と後）を示し、編集そのものの承認を取る。
   引き継ぎへの同意だけの段階では、編集案を引き渡さない。承認された案と所見をユーザーに返し、Claude 側の
   /manage-skill でその編集を行うよう案内する。Codex 側への反映は Claude 側から /sync-ai で行う。
4. **コードの修正**なら: ユーザーの作業として示す。このスキルは実装コードを一切書かない。
5. README の一覧とディスクのずれに当たったら、`$sync-readme` へ渡す。ここで一覧を直さない。
6. すべての所見を回す。ユーザーはいつでも打ち切れる。

### 書き込みの範囲

書くのは、承認を得た項目について、**いまの木の振る舞いを述べる層の `README.md` の本文**に限る。
規則・保証・慣習として追記する案で、それを落とす検査を名指せないものは報告に残す
（[ADR-0701](../../../docs/adr/0701-documentation-ownership-and-language.md) 決定12、`AGENTS.md` *トリップワイヤ* 6）。

次は書かず、報告だけにする。

| 書かないもの | 理由 |
| --- | --- |
| Contract の表と木の食い違い | 下の段落 |
| supported / unsupported の変更 | 要求を責務外と判断することは停止点である（[ADR-0102](../../../docs/adr/0102-use-case-centric-scope.md) 決定5・7、`AGENTS.md` *手を止めてよい場所*） |
| `公式実装の参照` の節 | `interpretation-audit` が持つ（[ADR-0206](../../../docs/adr/0206-official-implementations-as-reference.md) 決定8・12・13） |
| terraform-docs の生成区間 | 生成物である（`AGENTS.md` *トリップワイヤ* 4） |
| `AGENTS.md`、ADR の本文 | 保護された文書である（`AGENTS.md` *保護された文書*） |
| 実装コード | このスキルの範囲の外 |

Contract の表は README の本文だが、公開契約を述べる（[ADR-0201](../../../docs/adr/0201-public-interface-policy.md)）。
表と木が食い違うのは、権威を主張する2つの情報源の食い違いであり（`AGENTS.md` *トリップワイヤ* 5）、ここで README を
木に合わせない。両方の位置を示して報告だけにし、どちらを動かすかをユーザーへ返す。木の側の `variable` / `output` を
変えることは公開契約の変更である。

書いた後は、`make ai-md-lint` の `MD_GLOBS` にこの回で書いたファイルのパスだけを渡す。ほかのゲートは CI に任せる。

## Step 5 —— 完了の報告（日本語）

```text
back-prop 完了（範囲: <X>、種別: <選んだ種別>）

[<層>]  所見 <N>、README の更新 <X>、Claude 側のスキル変更として返したもの <Y>、コードの修正を返したもの <Z>、報告だけ <R>、無視 <W>

所見の合計: <sum>、README への書き込み: <sum>、報告だけ: <sum>
```

**覆わなかったものを平明に述べる** —— 範囲から外した層、選ばなかった種別、走らせられなかった detector。述べない省略は
「そこは綺麗だった」と読まれる。

## AI の変更範囲

下書きの承認を求める前に、パスを `AGENTS.md` の *変更してよい範囲* と照合する。既定で書ける層の README は
`usecases/`・`modules/`・`env/` の配下に限る。
`scripts/` の README は、そのパスの編集が明示されている場合に限って書き込み候補とし、ほかは報告だけにする。
detector は一切書き込まない。

## やる / やらない

- 何かを読む前に、範囲と種別を1回で確かめる
- ベースは `commit` / `submit-pr` と同じ解き方で解く。解けなければ止める
- 層の一覧は実行のたびにディレクトリを列挙して得る
- 解いたファイル一覧を渡し、層ごとに委任する。並行にできるときはまとめて起動する
- どの判断よりも先に集約を見せる。綺麗な実行でこそ、見た層を名指す
- 書く前に、理由と変更の前と後の下書きを見せる
- スキルの編集対象と変更案を示して編集の承認を取り、承認済みの案を Claude 側の /manage-skill で行うようユーザーに返す
- detector に書かせたり、ユーザーに訊かせたりしない
- 実装コード・ADR の本文・`AGENTS.md`・supported / unsupported・`公式実装の参照` の節・生成区間を書かない
- 該当が3か所未満の (B) を所見にしない
- 検出には共有の基準を参照する
- commit / push しない
