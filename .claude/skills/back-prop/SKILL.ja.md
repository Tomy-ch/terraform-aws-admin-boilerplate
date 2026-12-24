---
name: back-prop
description: Sweep for drift between what this repository's declarations say and what its tree does, across layers — a `usecases/<name>/README.md`, Contract table, supported / unsupported list or `AGENTS.md`'s wiring-state section that describes something the tree no longer does; a shape the tree repeats at three or more sites that no README documents; a skill whose body restates a rule a README or ADR already owns. It fans read-only detectors out per layer, shows the whole surface first, then runs a per-item approval loop and writes only the approved README prose itself. Use it after a change that touched several use cases, modules or env roots, before a release, or as a periodic sweep — 「README とコードのずれを洗って」「宣言が古くなっていないか」「back-prop」. Do NOT use it to fix a README's file listing against disk (`sync-readme`), to review one diff (`/impl-review`, whose `doc-accuracy` and `declaration-drift` finders cover a single change), to judge comment stock (`settle-comments`), to re-check the `公式実装の参照` records against upstream (`interpretation-audit`), or to change implementation code, ADR bodies or supported / unsupported — those are reported, never written.
---

# Back Prop

層をまたいだ drift の検出の統合役である。**読み取り専用の detector を層ごとに並行で起動し**、集約したうえで、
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
- **1つの変更のレビュー** —— `/impl-review`。`doc-accuracy` と `declaration-drift` の finder は、その変更が触れた範囲の
  ずれを見る。こちらは変更に依らず層ごとに掃く。
- **コメントの在庫** —— `settle-comments`。
- **`公式実装の参照` の節と公式のいまの言い分の一致** —— `interpretation-audit`。
- **実装コードの修正。** 所見は示す。直すのはユーザーである。

## 形: 並行の detector と、統合役の承認

検出は読み取り専用の [`drift-detector`](../../agents/drift-detector.md) へ任せ、**範囲内の層ごとに1回ずつ、すべて
1つのメッセージで起動して並行に走らせる。** 役の定義は1つ、起動は複数である —— 層ごとに役のファイルを置くと、
同じ論理を層の数だけ保守することになり、腐るのは写しの側である。

detector は所見を理由と選べる手とともに示すだけで、ユーザーに訊かず、書き込まない。承認と書き込みのループは
**ここ**で、集約の後に単一の流れで回る。

**検出の基準は [`prompts/detect-drift.md`](prompts/detect-drift.md) が単独で持つ。** このスキルも役の定義も
基準を書き直さず、どちらもそのファイルを読む。以下にあるのは組み立ての手順だけである。

## Step 0 —— 範囲と種別を確かめる（`AskUserQuestion` 1回）

差分から既定を判定したうえで、2問をまとめて訊く。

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

変更ファイルをパスでこれらの層に写し、層ごとのファイル一覧を持って **detector に渡す**（detector が git を解き直さない
ようにするため）。

`AGENTS.md` *現在の配線状態* は、どの層の宣言でもある。「リポジトリ全体」か、`AGENTS.md`・`env/**`・`usecases/**` の
いずれかが範囲に入るときは、(A) の対象として `docs` の起動に含める。

(C) を選んだときは散文のまとまりも解く —— 層の `README.md`、`docs/adr/*.md`、`usecases/*/docs/adr/*.md`、`.claude/skills/*/SKILL.md` の本文。
「変更ファイルのみ」なら差分と交わらせる。交わりが空でなければ `docs` の detector の起動を1つ足す。リポジトリ全体なら
常に足す。**(C) は `docs` の起動にだけ渡し、層の起動の `categories` から外す** —— 層ごとに渡すと、同じスキルの同じ
写しが層の数だけ所見になる。

**差分は起動する層を絞るのに使い、照合に要るものを削らない。** 層の起動には、変わったファイルに加えて、その層の
README と、照合に要る正本（README が名指す `.tf`・テスト・ADR）を `files` に入れる。(C) の `docs` の起動には、**照合する両側**を入れる。
README・ADR が変わったなら、それを言い直しうるスキルの `SKILL.md` を足す —— パスで名指すスキルに加えて、ADR の番号
（`ADR-<番号>`）や、規則の主題の語で `rg` して当たるスキル。スキルが変わったなら、そのスキルが言い直しうる README・ADR
（本文が名指すもの、同じ主題の語で当たるもの）を足す。

**選んだ種別について、走査の対象が1つも無いときだけ**、そう述べて綺麗に終える。拡張子で判定しない —— `scripts/` の
Go だけの変更でも、`scripts/README.md` の記述と照らす対象になる。

## Step 2 —— detector を並行で起動する

範囲内の層ごとに、**Agent ツール**で `drift-detector` を起動する。**1つのメッセージの中で複数の呼び出し**として出し、
並行に走らせる。それぞれに渡すもの:

- `layer` —— 層の名前。散文だけの起動なら `docs`
- `files` —— Step 1 で解いたファイル一覧
- `categories` —— 選ばれた種別の部分集合
- `baseRef` —— ベースブランチ

各 detector の最後のメッセージが、その所見そのものである。層の名前と一緒に集める。

> この環境で役を起動できないときは、代わりに `prompts/detect-drift.md` をその場で辿る —— 承認と書き込みのループは、
> それでも統合役が単一の流れで回す。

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

1. 所見を「書き込みの可否」で3つに分ける。
   - **統合役が書ける** —— 層の README の本文。下の 2 へ
   - **引き継ぐ** —— スキルの本文（種別 C）。下の 3 へ。ここで書かず、`/manage-skill` への引き継ぎに同意を取る
   - **報告だけ** —— それ以外。承認にかけず、誰の判断かを添えて報告に残す

   前の2つについて、detector が示した選べる手で `AskUserQuestion`（コードの修正 / README の更新 / 規則の緩和 /
   スキルの簡略化 / 無視）。
2. **README の本文**の変更が承認されたら: 理由を述べ、変更の前と後の下書きを見せ、最後の確かめの後に書く。
3. **スキル**の変更への引き継ぎに同意を得たら: ここで本文を編集せず、所見を添えて `/manage-skill` へ渡す。あれが
   `.claude/skills/**` の唯一の入口で、Claude 専用でないスキルの `/sync-ai` もあれが呼ぶ。`/manage-skill` は起動を編集の
   指示として扱うので、**渡す前に、対象のパスと変更の案（前と後）を見せて、編集そのものの承認を取る。** 引き継ぎへの
   同意だけでは編集に進まない。
4. **コードの修正**なら: ユーザーの作業として示す。このスキルは実装コードを一切書かない。
5. README の一覧とディスクのずれに当たったら、`/sync-readme` へ渡す。ここで一覧を直さない。
6. すべての所見を回す。ユーザーはいつでも打ち切れる。

### 書き込みの範囲

書くのは、承認を得た項目についての**層の `README.md` の本文だけ**であり、その中でも**いまの木の振る舞いを述べる事実の
記述だけ**である。規則・保証・慣習として書き足す案（「〜にする」「〜を保証する」）は、それを落とす検査を名指せない限り
報告だけにする —— 承認の有無に関わらず、検査手段を持たない主張を文書に足すことになる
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

書いた後は、**この回が書いたファイルだけ**に `make ai-md-lint` を当てる。ほかのゲートは CI に任せる。

## Step 5 —— 完了の報告（日本語）

```text
back-prop 完了（範囲: <X>、種別: <選んだ種別>）

[<層>]  所見 <N>、README の更新 <X>、/manage-skill へ <Y>、コードの修正を返したもの <Z>、報告だけ <R>、無視 <W>

所見の合計: <sum>、README への書き込み: <sum>、報告だけ: <sum>
```

**覆わなかったものを平明に述べる** —— 範囲から外した層、選ばなかった種別、走らせられなかった detector。述べない省略は
「そこは綺麗だった」と読まれる。

## AI の変更範囲

このスキルの起動は、`AGENTS.md` *変更してよい範囲* を広げない。書いてよいのは既定の範囲（`usecases/`・`modules/`・`env/`）の
層の `README.md` だけである。`scripts/` の下の README は既定の範囲の外なので、ユーザーがそのパスの編集を明示したときだけ
書き込みの候補にし、そうでなければ報告だけにする。下書きの承認の前に、パスが範囲の中かを確かめる。detector は一切書き込まない。

## やる / やらない

- ✅ 何かを読む前に、範囲と種別を1回で確かめる
- ✅ ベースは `commit` / `submit-pr` と同じ解き方で解く。解けなければ止める
- ✅ 層の一覧は実行のたびにディレクトリを列挙して得る
- ✅ detector を1つのメッセージで並行に起動し、解いたファイル一覧を渡す
- ✅ どの判断よりも先に集約を見せる。綺麗な実行でこそ、見た層を名指す
- ✅ 書く前に、理由と変更の前と後の下書きを見せる
- ✅ スキルの本文の変更は `/manage-skill` へ渡す
- ❌ detector を逐次に起動する、detector に書かせる・訊かせる
- ❌ 実装コード・ADR の本文・`AGENTS.md`・supported / unsupported・`公式実装の参照` の節・生成区間を書く
- ❌ 該当が3か所未満の (B) を示す
- ❌ 検出の基準をここへ書き直す（`prompts/detect-drift.md` を指す）
- ❌ commit / push する
