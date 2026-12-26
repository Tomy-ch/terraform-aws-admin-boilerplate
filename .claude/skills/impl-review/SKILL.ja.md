> このファイルは `SKILL.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。スキル（役）としては読み込まれません。

# Impl Review

手元で走らせる、独立した、敵対的な、**別のモデルによる**コードレビューである。実装者自身のモデルには死角がある。別のモデルでレビューし、その死角を捕まえることが要点のすべてである。finder → verify の型の上に、変更について CI のゲートが何と言ったかを、予想する代わりに読む機械の段を足している。

## 使う場面

- commit・PR の作成の前に、実装者のモデルが自分では出さない第二の意見を得る。
- 決定を持つ領域（`docs/adr/**`、`.github/settings/**`、`mise.toml`、`.github/egress.toml`、`*-pin.toml`）に触れたとき。宣言と実体のずれは、テストが通ったままで成立する。
- 検査そのもの（`scripts/**` のツール、`.makefiles/**`、workflow）を足したり直したりしたとき。**ゲートは「何も見ずに緑を報告する」方向へ壊れる**ので、通ったことは働いていることの証拠にならない。

使わない場面:

- スタイル・書式 —— `make go-fmt` / `make go-lint`。
- 修正の適用 —— このスキルはソースに対して読み取り専用である。報告し、直すのは利用者である。
- テストの監査（`/test-review`）—— 下位の段ではなく対等な相手である —— と、コメントの監査（`/settle-comments`）。コメントは、このレビューが依頼される前に、実装が既に整理している。

## 契約

| | |
| --- | --- |
| **持つもの** | 変更そのもの（adr-conformance / adr-placement / gate-discipline / security / correctness / declaration-drift / doc-accuracy） |
| **しないこと** | テスト観点（`test-review`）/ コメント観点（`settle-comments`）/ 他スキルの呼び出し |
| **始まるとき** | レビュー可能な差分とその意図が存在するとき |
| **止まるとき** | tier 1 の finding が人間の設計判断を要するとき |

## 中心の考え —— reviewer ≠ implementer

偏りを減らすことは設計上の制約であって、あれば良いものではない。だからレビュアーは、**コードを書いた者とは別のモデルの subagent** として走る。

- レビュアーの agent（`adversarial-reviewer`、`review-verifier`）は frontmatter の既定が **`sonnet`** であり、通常の Opus の実装者と異なる。
- **レビュアーのモデルは、利用者が手順 0 で選ぶ。** 選択肢は `fable`（Fable 5）/ `sonnet` / `opus` / `haiku` と、セッションの実装者 ≠ のモデルに解決する*自動*の既定である。選んだモデルを、`Agent` ツールの `model` パラメータで、すべてのレビュアーの subagent に渡す（agent ファイルの既定の `sonnet` より優先する）—— 例えば深掘りには `opus`、安価な発散のパスには `haiku`、新しい独立の視点には `fable`。
- **取りまとめ側は reviewer ≠ implementer を必ず保証する。** 利用者がセッションの実装者と同じモデルを選んだら、別のモデルによる偏りの低減を損なうと警告し、続ける前に確かめる。レビュアーと実装者が同じモデルになるのを、黙って許さない。
- **Claude のどのモデルを選んでも、finder・verifier・実装者は同じ会社の学習を共有する。** 偏りの重なりを減らすため、Codex CLI（別の会社のモデル）を追加の finder として並行に走らせる（手順 2a）。その指摘も `review-verifier` を通し、そのまま採らない。手順は `.claude/skills/impl-review/references/codex-reviewer.md` が持つ。
- レビュアーの subagent は**読み取り専用**である（agent ファイルが Edit・Write を与えない）—— 所見を返すだけであり、このスキルはソースを一切変えない。何を変えるかは、報告を見て利用者が決める。

**このスキルは変更を監査し、それ以外を監査しない。** テストのレンズもコメントのレンズも持たず、
他のスキルを呼ばない。それらは `/test-review` と `/settle-comments` の主題であり、`AGENTS.md` の
レビューの段取りに従って、それぞれがこのスキルと並んで、それ自身として依頼され走る。次のスキルを
走らせようと申し出るレビュースキルは、主題をそれぞれ独立に答えられないものにし、1つのスキルの問いの
ずれが、そこを通ったすべての流れから他の2つを黙って落とすことを許す。

## 優先順位 —— 所見は集めるだけでなく、順位を付ける

レビュアーは食い違い、重なり、同じ事実を2つの語彙で報告する。順位が無ければ、報告は平らな一覧になり、
集約の境界の誤りより、finder が「high」と呼んだコメントの細かい指摘が上に来る。手順 2 の表の tier が
その順位である。

| Tier | レンズ | 何を決めるか |
| --- | --- | --- |
| 1 | `adr-conformance`, `adr-placement` | 決定に従っているか、その決定が正しい範囲を拘束しているか —— コードが**何であるべきか** |
| 2 | `gate-discipline`, `security`, `correctness` | それが**働くか** —— とくに、検査が黙って範囲を縮めていないか |
| 3 | `declaration-drift`, `doc-accuracy` | 宣言と実態が**離れていないか** |

**上の tier の変更は下へ伝わる。下の tier は、原則として上へ作用しない。** ADR に反する実装を直せば、
その実装に対して検証した振る舞いは無効になる。命名の指摘が決定を覆すことはない。ここから4つの帰結が
従い、どれも提案ではなく規則である。

1. **報告を tier の順に並べ、tier の中を重大度の順に並べる** —— 重大度だけでは並べない。tier 3 の
   `high` は `adr-conformance` の `medium` の下に置く。ADR の所見が、下の所見の対象のコードを消しうる
   からである。
2. **依存する上の tier の所見が未解決の間、下の tier の所見を 保留 とする。** 報告はし、何を待っているか
   を述べ、対応できるものとして出さない。上の tier の決定が下りたら確かめ直す。消えることが多い。
3. **2つの tier が同じ事実を報告したら、上の tier の枠を残し、下の方を裏付けとして畳み込む** ——
   2件ではなく1件である。1つの事実を2件にすると2つの問題に読め、変更の見かけの危険を二重に数える。
4. **同じ tier のレンズの一致は確度を上げる。下の tier からの一致は、上の所見の重大度を上げない。**
   tier 2 の2つのレンズが独立に同じ欠陥に達したことは強い証拠である —— そう述べる。tier 3 のレンズが
   tier 1 の所見に同意しても重大度には何も足さない。ただし裏付けとして挙げてよい。

**例外は緊急度であり、それに気づくのはあなたの仕事で、解決するのは仕事ではない。** 下の tier の所見の
方が急ぐことがある —— 何も見ずに緑を報告するゲートは、ADR の議論を待たない。下の tier の所見が、上の
tier を上回るほど重大に見えたら、**黙って並べ替えない。両方を示して利用者に訊く。** 順位は、通常の
食い違いを人なしで解決するためにある。順位を破る所見こそ、人が見るべき場合である。

## 手順 0 —— スコープを確かめる

すぐに `AskUserQuestion` を呼ぶ。ブランチとベースを比べてスコープの既定を決める。未マージの commit があれば「変更ファイルのみ」、無ければ「作業ツリーの全体・特定のパス」を既定にする。

ベースは次のように解決する —— レビューは pull request が見せるのと同じ差分を覆わなければならないので、
既存の PR の `baseRefName` が勝つ。PR が無ければ、`make base-branch` が `origin` の実際の状態から最新の
リリース線を解決する（このリポジトリのベースは常に `release/*` のブランチである）。
`gh repo view --json defaultBranchRef` へ逃げない。GitHub の既定ブランチは前のリリース線を答え続け、
誰もレビューを頼んでいない1世代分の変更へ、差分を黙って広げる。

```sh
BASE=$(gh pr view --json baseRefName -q '.baseRefName' 2>/dev/null || make -s base-branch)
test -n "$BASE" || { echo "ベースブランチを解決できませんでした"; exit 1; }
git diff --name-only "origin/${BASE}...HEAD"
```

```text
質問: どの範囲をレビューしますか？
選択肢:
  - 変更ファイルのみ（ベースブランチとの diff）  ← 未マージのコミットがある場合の既定
  - 作業ツリーの未コミット変更（git status の差分）
  - 特定のパス/ファイルを指定
  - キャンセル
```

### レビュアーのモデルの選択

同じ `AskUserQuestion` の呼び出しで（スコープと並ぶ2つ目の質問として）、レビュアーの subagent を
どのモデルで走らせるかを訊く。既存の段に加えて `fable`（Fable 5）を選べる。

```text
質問: レビュアーをどのモデルで実行しますか？（バイアス低減のため 実装者 ≠ レビュアー を推奨）
選択肢:
  - 自動（実装者と異なるモデルを既定選択）  ← 既定
  - fable（Fable 5）
  - sonnet
  - opus（深掘り）
  - haiku（安価・高速な発散パス）
```

*自動* は、実装者が `sonnet` でなければ agent ファイルの既定（`sonnet`）に、そうでなければ別の段に
解決する。利用者が実装者自身のモデルを選んだら、（中心の考えのとおり）別のモデルによる保証を弱めると
警告し、続ける前に確かめる。選んだモデルは、手順 2 と手順 3 のすべての `adversarial-reviewer` /
`review-verifier` の `Agent` 呼び出しへ、`model` パラメータで渡す。

### Codex のモデルの選択

既定のスコープで Codex が走るなら（未マージの commit があり、ブランチの比較が既定のとき）、同じ
`AskUserQuestion` に3つ目の質問として Codex のモデルを並べる。いつ訊くか・訊かないか（作業ツリーの差分、
`--codex-model`、`codex` の不在）は `.claude/skills/impl-review/references/codex-reviewer.md` §1、推奨の選び方（難易度の目安）と
選択肢の形は `.claude/skills/impl-review/references/codex-run.md` §2 が持つ。

**質問は3つで、それより多くない。** ここにテストの質問もコメントの質問も無い。それらの主題は
`/test-review` と `/settle-comments` に属し、利用者が別に依頼する。ここへ畳み込めば、1つの主題についての
決定を、別の主題のために始めた実行の中へ置くことになり、このスキルを、他の2つが思い出される唯一の点にする。

### フラグ

- `--codex-model <model>` —— 手順 2a の Codex のモデルを固定し、Codex の質問を出さない。`none` なら手順 2a を走らせない。
- `--no-comment` —— 手順 6 を止め（PR へ投稿しない）、手元の報告だけを作る。**既定は投稿する側である**: 現在のブランチに開いた PR があれば、このフラグが無い限り、手順 6 が残った所見をインラインのレビューコメントとして投稿する。

## 手順 1 —— 文脈を集める

```bash
make -s closed-loop-mark NAME=reviewStartedAt >/dev/null 2>&1 || true   # 窓に段を打刻する（ADR-0703 決定7）。失敗しても止めない
```

- ベースの ref を解決し、レビューの対象を作る: `git diff <base>...HEAD`（未コミットなら `git diff`）、
  および変更ファイル一覧（`git diff --name-only ...`）。
- **触れた区分を判定する。** 区分ごとに走るレンズが変わる。

  | 区分 | パス | 何が壊れ得るか |
  | --- | --- | --- |
  | 決定（root） | `docs/adr/**` | 決定と実装の乖離、supersede の連鎖、番号参照、**ユースケース固有の判断が root へ漏れていないか** |
  | 決定（use-case） | `usecases/<use-case>/docs/adr/**` | root ADR の上書き、昇格すべき判断の据え置き |
  | 運用機構 | `scripts/**` | **検査が対象を失ったまま緑を返す** |
  | 宣言 | `mise.toml` / `.github/settings/**` / `.github/egress.toml` / `*-pin.toml` | 宣言と実態のずれ |
  | CI | `.github/workflows/**` / `.github/actions/**` | 起動しない check、権限の過剰、補間の注入 |
  | 実行形態 | `docker/**` / `docker-compose.yaml` / `.makefiles/**` | 版の出所の二重化、検査の定義の重複 |
  | インフラ | `usecases/**` / `modules/**` / `env/**` / `*.tf` | 公開契約、最小権限、Policy invariant、テスト層の割当 |

- **宣言を触った変更は、それを読む側をすべて洗う。** 版・パターン・許可リストは複数箇所が読む。
  片方だけが更新された状態は、両方を実行するまで検出できない。

- **どの ADR 集合が支配するかを先に決める。** ADR は2階層である（ADR-0001 決定12-14）。

  ```sh
  # root
  ls docs/adr/*.md
  # 触れたユースケースの use-case ADR（存在すれば）
  ls usecases/<use-case>/docs/adr/*.md 2>/dev/null
  ```

  **配置そのものが所有範囲を表す**（決定14）ので、「どこに置かれているか」は読み飛ばす書式ではなく、
  その決定が誰を拘束するかの宣言である。usecases/foo/ を触った変更は、root ADR と
  usecases/foo/docs/adr/ の**両方**に拘束される。usecases/bar/docs/adr/ には拘束されない。

## 手順 2 —— finder を広げる（別のモデル、並行）

すべての finder を並行に起動する（`Agent` の呼び出しをすべて1つのメッセージで出す）。中心の考えの
モデルの規則を当てる —— 手順 0 で利用者が選んだレビュアーのモデルを、`model` パラメータで、すべての
`Agent` 呼び出しへ渡す。

`doc-accuracy` のほかは `adversarial-reviewer` を使う（`agentType: "adversarial-reviewer"`、`label` は `find:<lens>`）。
`doc-accuracy` は散文の主張を実物で確かめる専用の役 `doc-reviewer` を使う（`agentType: "doc-reviewer"`、`label` は `find:doc-accuracy`）。
どちらにも手順 0 で選んだ reviewer のモデルを渡し、所見は同じく手順 3 の `review-verifier` を通す。
`doc-accuracy` には、共通の中身に加えて、対象の文書の一覧と行の方針（diff の範囲なら変わった行を含む文、明示のパスなら
文書の全体）と、照合に使う木（既定は作業ツリー、commit を名指すならその時点の木）を渡す。手順 2a の Codex にも同じ条件を渡す。
対象の文書の一覧には英語の正本だけを入れ、日本語の訳（`*.ja.md`）は入れない —— 訳と正本の構造の一致は `make doc-pair-lint` が
機械で見る（ADR-0701 決定7）。訳の文の意味のずれは、訳を変えた変更の中で `/canonicalize-doc` の読み合わせが持つ。
**同じメッセージで手順 2a の Codex を background で起動する。**

| Finder | Tier | 走らせるとき | 見るもの |
| --- | --- | --- | --- |
| `adr-conformance` | 1 | 常に | 変更が触れた領域を所有する ADR の決定に反していないか。**ADR を読まずに書けるなら、それはこのレンズの対象ではない** |
| `adr-placement` | 1 | `docs/adr/**` または `usecases/*/docs/adr/**` を触れたとき | 決定が正しい階層に置かれているか、依存方向が root → use-case を保っているか |
| `gate-discipline` | 2 | `scripts/**` / `.makefiles/**` / `.github/workflows/**` を触れたとき | 検査が**対象を持たないまま成功で返る**経路、握り潰した戻り値、黙って範囲を縮める分岐 |
| `security` | 2 | 常に | 最小権限、資格情報の経路、秘密の露出、注入 |
| `correctness` | 2 | 常に | 論理の誤り、境界、エラーの扱い |
| `declaration-drift` | 3 | 宣言を触れたとき | 宣言を読む側がすべて追随しているか。版・パターン・許可リストの二重化 |
| `doc-accuracy` | 3 | 文書（`**/README.md`・`docs/**`・`usecases/*/docs/**`。`.claude/**`・`.codex/**` を除く）を触れたとき | 変わった散文の主張が木と合っているか、検査手段の無い主張を足していないか（ADR-0701 決定12・13）。変わった宣言を読む側への波及は `declaration-drift` が見る。2つが同じ事実を返したら1件に畳み、`declaration-drift` の枠で書く |

各プロンプトには必ず含める: レンズ名とその定義、base ref と変更ファイル一覧と diff、そして
**その領域を所有する ADR へのポインタ**（`docs/adr/README.md` と、該当する ADR のパス）。

### `adr-placement` レンズの定義

ADR-0001 の配置・所有権・依存方向・昇格を見る。**ADR の中身の是非ではなく、その決定が誰を拘束する
ことになっているか**が主題である。

- **配置**（決定12-14）—— repository-wide なら `docs/adr/`、特定ユースケースの内部実装に関する判断なら
  `usecases/<use-case>/docs/adr/`。resource 単位の root ADR を新設していないか（決定16）。
- **主語**（決定15）—— 主語が AWS resource になっていないか。「Security Group をどう作るか」ではなく
  「当該ユースケースのネットワーク境界をどう保証するか」であるべき。
- **依存方向**（決定17-19）—— **root ADR が特定ユースケースの実装詳細へ依存していないか。** 例示として
  触れる場合も、その存在を前提とした記述になっていないか。これは `make adr-lint` の検査項目5が
  `usecases/<use-case>/` そのもの、またはその配下の path への参照を機械的に見るが、**path を書かずに前提だけ持ち込む形は
  機械では捕まらない** —— そこがこのレンズの取り分である。
- **昇格**（決定20-22）—— 2つ以上のユースケースへ同じ原則が当たっているのに use-case ADR のままか。
  逆に、「同じ resource を使っている」「実装が似ている」だけを根拠に root へ上げていないか（決定21）。
  **昇格の判断そのものは停止点である**（`AGENTS.md`）—— finding として挙げ、勝手に決めない。
- **何を ADR にしないか**（決定24-25）—— 守られなくても何も壊れない規定が ADR に入っていないか。
  「その規定が破られたとき、何が壊れるか」を述べられるかで判定する。

### `gate-discipline` レンズの定義

このリポジトリの署名的な故障モードを見るレンズであり、他のリポジトリから持ち込んだものではない。

> ゲートは「何も見ずに、きれいな実行を報告する」方向へ壊れる。

具体的に探すもの:

- 検査対象が 0 件のときに成功で返る経路（番兵が無い、または番兵を迂回できる）
- 解釈できない入力を**取りこぼし**として扱う（エラーにしていない）
- 戻り値のエラーを握り潰している
- 抽出を伴う検査で、抽出件数を独立した経路と突き合わせていない
- 検査の定義が2箇所にあり、片方だけが更新され得る
- 抑止に理由と撤回条件が無い、または抑止の単位が広すぎる（規則やスキャナ単位）

**ここにテストやコメントを監査するレンズは無い。** 変更がテストされていないという所見は
`/test-review` に、コメントの中身についての所見は `/settle-comments` に属する。レンズが通りがかりに
どちらかを見つけたら、補足の節に観察として書き、それを所有するスキルを名指す。

## 手順 2a —— Codex reviewer（別の会社のモデル、並行）

手順は `.claude/skills/impl-review/references/codex-reviewer.md`（差分と観点の渡し方、指摘の扱い、報告）と、そこが指す
`.claude/skills/impl-review/references/codex-run.md`（木の取り出し、起動と時間切れ、片付け）に従う。手順 1 の差分も、そこで確定する
head の SHA までで取る。このスキルが決めるのは次の3つだけである。

- **差分の対象**: `.`（差分の全体）。
- **観点として埋める節**: 正本（`SKILL.md`）の、見出しが `## Step 2 —` で始まる節（finder の表と、各レンズの定義）。表の
  「Run when」の列も渡す —— 当たらない区分のレンズは Codex にも見させない。
- **失敗の筋書き**: 「どの入力・状態で何が起きるか」。

## 手順 3 —— 敵対的に検証する

すべての所見 —— Claude の finder のものと Codex のもの（手順 2a。`.claude/skills/impl-review/references/codex-reviewer.md` §4 のとおりに扱う）—— を集め、
（file, line, claim）で **dedup** する。2つのレンズが同じ事実を報告したら、優先順位の規則4を当てる: 上の tier の
枠を残し、下の方を裏付けとして畳み込み、1件の所見として先へ運ぶ。文面の dedup だけではこれを捕まえられない:
同じ欠陥が、アーキテクチャの違反としても、型の設計の提案としても書かれて届き、両方を出せば二重に数える。残った所見ごとに `review-verifier` の subagent を1つ（並行に）起動し、その1件の所見と base ref を渡す。`agentType: "review-verifier"`、`label` は `verify:<file>` のように、`model` は手順 0 で利用者が選んだレビュアーのモデルを使う（同じ reviewer ≠ implementer の規則）。Codex の所見も、Claude の所見とまったく同じ verifier を通す。

- **CONFIRMED** と **PLAUSIBLE** の所見を残す。**REFUTED** は落とす（ただし報告のために件数を残す）。
- critical・high の所見で1つの判定が心許ないときは、verifier を2-3起動し、多数決に従う —— 重要な所見では、1つの意見より多様さが勝る。

## 手順 4 —— 機械の検証（ゲートが何と言ったかを読む）

**レンズの報告より、決定的な検査の出力が上位に立つ。** 触れた区分のゲートが何と言ったかを、報告へ載せる。
読む場所は Pull Request の CI である。レビューする head に Pull Request が在るなら、各ゲートの結果をそこで読む
（`gh pr checks <n>` と、落ちた step のログ）。その head について CI がまだ報告していないとき、Pull Request が無いとき、
未コミットの変更をレビューするとき（CI はそれを見ていない）は、そのゲートに「CI で確かめる」と書く。誰も走らせていないゲートに「通るはず」と書かない。

検査を手元で走らせるかは、`AGENTS.md` の *使うコマンド* が決める。このスキルでそれに当たるのは1つの場合である ——
1つのゲートが、所見が正しいかを決着させるとき。所見を集めた後に、決着に足りる最小の範囲で、そのゲートを1回走らせる。

| 触れた区分 | 判定するゲート |
| --- | --- |
| `scripts/**` | `make ai-go-test` / `make ai-go-lint` / `make ai-go-fmt-check` / `make ai-test-mapping` / `make ai-cover-gate` |
| `docs/adr/**` / `usecases/*/docs/adr/**` | `make ai-adr-lint` |
| `.github/**` | `make ai-actions-lint` / `make ai-zizmor` / `make ai-egress-check` / `make ai-pin-actions-check` / `make ai-pin-images-check` / `make ai-pin-runners-check` |
| `.github/settings/**` | `make ai-required-check-lint` |
| `docker/**` | `make ai-docker-lint` / `make ai-trivy-config` |
| `*.md` | `make ai-md-lint`。`.claude/skills/**` なら `make ai-skill-lint` も |
| `usecases/**` / `modules/**` | `make ai-ref-record-lint` |
| `usecases/**` / `modules/**` / `env/**` / `*.tf` | `make ai-tf-fmt-check` / `make ai-tf-validate` / `make ai-tf-test` / `make ai-tf-lint` / `make ai-trivy-config` / `make ai-checkov` / `make ai-kics` / `make ai-semgrep` / `make ai-tf-policy` |
| `.makefiles/terraform/**` / `scripts/terraform/tf-gates/**` / `scripts/terraform/tf-policy/**` | `make ai-tf-validate`（本走査の前に canary を走らせる）/ `make ai-tf-policy` |

**ゲートを名指す前に、`make help` で対象が実在するか確かめる**（表の `ai-` を外した名前で照らす）。この表は現時点の配線であり、`make` が
持っていないターゲットの結果を報告しない。何が未配線かは `AGENTS.md` *現在の配線状態* が持つ
—— 無いものを「通った」と書くのが、このスキルが最も避けるべき報告である。

**結果はそれ自身が報告したとおりに載せる。** 行や件数を落とすフィルタ越しに報告しない。
ゲートが落ちた場合、その出力はレンズの findings より先に置く。

## 手順 5 —— 報告をまとめる（日本語）

日本語の報告を1つ作る。

```text
## ローカルレビュー結果（reviewer: <model> / implementer: <model>）

スコープ: <base>...HEAD（<N> files） / lens: <実際に走らせた lens のみを列挙>
Codex: <model>（<推奨の理由 / 呼び出し側の指定>） / <完了・指摘 n 件 | 未実行（理由） | 失敗（理由） | 時間切れ>
finder の由来: Claude のレンズ <a> 件 / Codex <b> 件 / 両方 <c> 件（dedup 後）
ゲートの結果: <CI で読んだゲートと判定（head の SHA） / 手元で走らせたゲートと判定>
CI で確かめるゲート: <まだ結果の無いゲート。無ければ「無し」>
未監査の観点: テスト（/test-review）・コメント（/settle-comments）は本スキルの対象外

### CONFIRMED（要対応）
- [重大度] タイトル — path:行
  - 問題 / 根拠 / 修正案
  - 由来: <レンズ名> / Codex / 両方
  - 検証: verifier 判定（+ 該当すればゲートの出力）

### PLAUSIBLE（要確認・判断保留）
- ...

### 補足
- REFUTED: <n> 件（finder が挙げたが verifier が否定。由来別に Claude <x> / Codex <y> / 両方 <z>）
- 対象外のゲートと、その理由（触れていない区分 / 未配線）
- 他スキルが所管する観点として気づいた点（あれば。所管スキル名を添える）
```

`lens:` の行には、実際に走ったレンズだけを並べる。`Codex:` の行は、手順 2a が走らなかったときも必須である —— それを落とした報告は、2つ目の会社のモデルが見たかのように読める。

**`未監査の観点:` の行は必須であり**、決まり文句ではない。このスキルは2つのレビューの主題の1つを監査し、
コメントの在庫は何も監査しない。どちらについても何も言わない報告は、それらを走らせていない者には完全な
レビューに読める。テストはここで見ていないこと、コメントの整理はこのレビューの前の実装に属することを
はっきり述べ、それらに一度も触れない `lens:` の一覧から推し量らせるのではなく、欠けていることを見える
ようにする。推奨へ和らげない —— 他の2つを走らせるかどうかはレビューの段取りの下で利用者が決める
ことであり、この行は、この実行が覆わなかったものを記録するだけである。

**tier を先に、tier の中は重大度の順に**並べ、CONFIRMED を PLAUSIBLE より先に置く（優先順位の規則1）。
上の tier の決定を待っている所見にはすべて `保留` を付け、何を待っているかを名指す（規則2）。どのゲートが
報告し、どれを CI に任せるかを必ず述べる —— 黙って省くと、そうでないのに「すべて覆った」と読める。

## 手順 6 —— 所見を PR のインラインコメントとして投稿する（既定。`--no-comment` で外す）

既定では、残った **CONFIRMED + PLAUSIBLE** の所見を、ブランチの PR へ**インラインのレビューコメント**として投稿する —— 1つの長い文のコメントではなく、所見ごとに1件、その `path:line` へ付ける。**REFUTED は決して投稿しない。** 手順 5 の手元の報告はどの場合も作る。この手順は足すものである。

投稿するのは、このスキル自身の所見だけである。`/test-review` と `/settle-comments` は、利用者が対応するための出力をそれぞれ作り、ここからそこへは手を伸ばさない —— 別のスキルの所見をこのスキルのレビューの下に投稿すれば、1つの主題の監査が別の主題の中で起きたように見える。

次のときは、この手順をまるごと飛ばす。

- `--no-comment` で起動されたとき、または
- 現在のブランチに開いた PR が無いとき（`gh pr view` が何も返さない）—— 手元の報告だけを残し、PR を作ることを申し出てもよい。

GitHub への投稿は外へ向かう操作なので、投稿の前に**1回**確かめる —— 件数と対象の PR を見せる（`AskUserQuestion`: 「<N> 件の指摘を PR #<番号> にインラインコメントとして投稿しますか？」/「投稿する」「投稿しない（ローカルレポートのみ）」）。

### 進め方

1. PR の番号、リポジトリ、コメントを付ける commit を解決する。

   ```sh
   gh pr view --json number,url -q '.number'        # PR number
   gh repo view --json nameWithOwner -q '.nameWithOwner'
   git rev-parse HEAD                                # anchor SHA
   git rev-parse @{u}                                # pushed head — warn if it differs from HEAD
   ```

   コメントを付ける commit は、PR へ push 済みの commit でなければならない。手元の `HEAD` ≠ `@{u}` なら、先に push するよう利用者に警告する（`commit_id` が PR に無いコメントを API は拒む）。

2. どの所見をインラインにできるかを決める。GitHub のインラインコメントは、PR の差分に在る行を指さなければならない。差分の hunk を解析する（`gh pr diff <PR> --patch` または `git diff <base>...HEAD`）。
   - 追加・文脈の hunk の中の `(path, line)` → インラインコメント、`side: "RIGHT"`。
   - 削除された行の `(path, line)` → インラインコメント、`side: "LEFT"`。
   - 差分の外（レビュアーが変わっていない文脈を参照した）→ インラインに**できない**。レビューの要約の `body` へ畳み込む。

3. レビューを1つ組み、すべてのコメントを一度に投稿する（N 件の単独のコメントではなく、1つのレビュー）。

   ```sh
   gh api --method POST repos/<owner>/<repo>/pulls/<PR>/reviews --input payload.json
   ```

   `payload.json`:

   ```json
   {
     "commit_id": "<SHA>",
     "event": "COMMENT",
     "body": "🔎 impl-review (reviewer: <model> + <Codex <codex-model> / Codex 未実行・失敗・時間切れ>) — CONFIRMED <n> / PLAUSIBLE <m>\n\ndiff 外で行アンカー不可の指摘:\n- <path>: <要約>",
     "comments": [
       {
         "path": "<file>",
         "line": <n>,
         "side": "RIGHT",
         "body": "🔎 [CONFIRMED · high] <問題の要約>\n\n根拠: <...>\n修正案: <...>\n由来: <レンズ名 / Codex / 両方>\n検証: <verifier 判定>"
       }
     ]
   }
   ```

   `event: "COMMENT"` を使う —— これは助言のレビューであり、`REQUEST_CHANGES` / `APPROVE` は決して使わない。すべてのコメントの本文の先頭に `🔎 impl-review`（または `🔎 [verdict · severity]` の札）を置き、人のレビューと区別できるようにする。

4. 頑健さ: API が一括を拒んだら（422 —— ある行が差分に無い）、問題のコメントを要約の `body` へ移して再試行する。何をインラインで投稿し、何を要約に回したかを後で報告する —— 所見を黙って落とさない。

## すること / しないこと

- ✅ レビュアーのモデル ≠ 実装者のモデルを保証する（利用者が手順 0 で選ぶ。実装者のモデルを選んだら警告して確かめる）。
- ✅ 所見に tier で順位を付ける（優先順位）: 報告を tier の順に並べ、上の所見を待つ下の所見を保留し、重複する事実を上の tier の枠へ畳み込み、下の tier の所見が上の tier を上回るほど重大に見えたら利用者に訊く。
- ✅ finder を並行に走らせ（1つのメッセージで複数の `Agent` 呼び出し）—— `doc-accuracy` を除くすべてのレンズは `adversarial-reviewer`、`doc-accuracy` は `doc-reviewer` で走らせる —— 同じメッセージで Codex のレビュアー（手順 2a）を起動する。
- ✅ 所見を由来別（Claude のレンズ / Codex / 両方）に数え、`Codex:` の行に、どのモデルがなぜ走ったか —— または、なぜ走らなかったか —— を述べる。
- ✅ 報告の前に、すべての所見を独立に検証する。REFUTED は落とす。
- ✅ 触れた区分に対応するゲートの結果を CI で読み、**それ自身が報告したとおりに**載せる。まだ結果の無いゲートには「CI で確かめる」と書く。落ちたゲートは findings より先に置く。
- ✅ すべての報告の `未監査の観点:` の行に、テストとコメントの在庫をここでは監査していないことを述べる。
- ✅ 既定で、CONFIRMED + PLAUSIBLE の所見をブランチの PR へインラインのレビューコメントとして投稿する（手順 6）。`--no-comment` のとき、または開いた PR が無いときは止める。
- ✅ PR へ投稿する前に1回確かめる（外へ向かう操作）。各コメントをその `path:line` へ付け、差分の外の所見はレビューの要約へ畳み込む。
- ❌ REFUTED の所見を投稿する、または `REQUEST_CHANGES` / `APPROVE` を使う —— 投稿するレビューは助言の `COMMENT` だけである。
- ❌ ソースを少しでも変える —— どのレンズも報告し、直すのは利用者である。
- ❌ テストやコメントを監査するレンズを育てる、またはここから `/test-review` や `/settle-comments` を呼ぶ。
- ❌ 誰も走らせていないゲートに「通るはず」と書く、またはゲートの判定を行や件数を落とすフィルタ越しに報告する。
- ❌ 報告を重大度だけで並べる、1つの事実を2つの tier から2件の所見として報告する、下の tier のレンズに上の所見の重大度を上げさせる、または下の所見が重大に見えたときに tier を黙って並べ替える —— 両方を示して訊く。
- ❌ レビュアーを実装者と同じモデルで走らせる。
- ❌ Codex の所見を `review-verifier` を通さずに採る、`tmp/` を含む木を Codex に見せる、または失敗・時間切れの Codex の回を黙って落とす。
- ❌ 推測のスタイルの細かい指摘を所見として報告する、または網羅したように見せるため一覧を水増しする。

## 確認の一覧

- [ ] スコープを `AskUserQuestion` で確かめ、ベースの ref を解決した。
- [ ] 手順 0 でレビュアーのモデルを選び、実装者のモデル ≠ であることを確かめた（同じなら警告して確かめた）。
- [ ] Codex のモデルを変更から理由付きで推奨した（または `--codex-model` から取った）。手順 2a を `git archive` で取り出した木（`.git` も `tmp/` も無い）で走らせ、後で消した —— または、その不在・失敗を報告した。
- [ ] finder を `adversarial-reviewer`（触れた区分に応じて `gate-discipline` / `declaration-drift` を含める）と、文書を触れたときの `doc-reviewer`（`doc-accuracy`）で並行に広げた —— テストのレンズもコメントのレンズも無い。
- [ ] 重複する事実を上の tier へ畳み込み、報告を tier、次に重大度の順に並べ、上の所見を待つ下の所見に `保留` を付けた。
- [ ] すべての所見を独立に検証した —— Codex のものも含めて。REFUTED は落とした（件数は由来別に残した）。
- [ ] 触れた区分のゲートの CI の結果を報告へ載せ（落ちたゲートは findings より先）、まだ結果の無いものには「CI で確かめる」と書いた。
- [ ] この実行から他のスキルを呼んでいない。
- [ ] 日本語の報告が1つ: CONFIRMED → PLAUSIBLE、ゲートの結果と CI に任せたゲートを明記、`未監査の観点:` の行がある。
- [ ] `--no-comment` か PR が無い場合を除き: 1回確かめてから、CONFIRMED + PLAUSIBLE をインラインの PR コメントとして投稿した（差分の外 → 要約の body）。REFUTED は除いた。`event: COMMENT`。
