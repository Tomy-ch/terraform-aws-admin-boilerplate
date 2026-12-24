---
name: cluster-bootstrap
description: >-
  Set up, route and wind down an agent cluster for this repository — one lead session (統括) plus several worker sessions, each a separate Claude Code window in its own git worktree, talking through cross-session messages. It sizes and names the workers, creates one worktree per worker, writes the first brief each worker receives (including the owner's standing answers to the questions other skills would ask), opens the lead's ledger, and tells every window which skill to load next: the lead goes on to `/cluster-lead`, each worker to `/cluster-worker`. It also holds the lead's wind-down procedure. Use it when the user wants to start, grow, shrink or close a cluster — 「クラスタを立ち上げて」「worker を増やして」「worker を畳んで」「窓を片付けて」. Do NOT use it for the lead's day-to-day running (`cluster-lead`) or for how a worker implements and reports (`cluster-worker`); a single session working one issue needs no cluster (`impl-issue`).
---

# Cluster Bootstrap

複数のセッションで分担する作業の、**入口**のスキルである。クラスタを立ち上げ、各窓に次に読むスキルを
渡し、最後に畳む。日々の回し方はここに無い —— 統括は `/cluster-lead`、worker は `/cluster-worker` が持つ。
`AGENTS.md` と ADR の規則は再掲しない。

## Contract

| | |
| --- | --- |
| **Owns** | worker の数と名前、worktree の用意、最初の指示と所有者の常設の答え、窓の間の連絡の作法、統括の台帳の開設、各窓への次のスキルの指定、統括が畳む手順 |
| **Never** | 作業の割り当ての判断（`/cluster-lead`）/ 実装（`/cluster-worker`）/ 所有者の本体の checkout での branch の切り替え |
| **Starts when** | クラスタの立ち上げ・増員・減員・終了を頼まれたとき |
| **Stops when** | 畳むときに、全窓の答えが揃わない（揃うまで何も外さない） |

## 役割の分担

| 担当 | 持つもの |
| --- | --- |
| 所有者（人） | 方針と停止点の決定、AWS の書き込み・break-glass・手元の apply、リポジトリ設定の適用、console でしか見られないものの読み取り、常設の答え（§2） |
| 統括 | 割り当て、計画の承認、判断（所有者へ上げるかの一次判断）、merge、昇格と apply の見張り、AWS の読み取り、所有者の手作業の段取り、記録、ノウハウの回収 |
| worker | 実装、テスト、レビューの手配、commit・push・PR の作成、PR の CI の追いかけ、リリース線の取り込み（衝突の解消） |

- エージェント（統括も worker も）は apply しない、break-glass を使わない、トリップワイヤを越えない。当たったら
  止めて所有者へ上げる（`AGENTS.md` *トリップワイヤ*）。
- worker が所有者でなく統括に訊く規則は `/cluster-worker` §4 が持つ。

## どの窓が、いつ、どのスキルを読むか

| 窓 | 最初に読む | その後 |
| --- | --- | --- |
| 統括 | このスキル（立ち上げ・増員・減員・終了のとき） | 立ち上げが済んだら `/cluster-lead` を読み、以後はそれで回す。/compact の後にも読み直す |
| worker | `/cluster-worker`（起動した直後、最初の作業の前） | 割り当てごとに、作業を持つスキル（`/impl-issue`・`/commit`・`/submit-pr` ほか）を `/cluster-worker` の流れの中で起動する。/compact の後に読み直す |

窓がスキルを読まずに動き出すと、役割の線が単独の窓の既定に戻る —— 単独の窓の既定は「所有者に訊く」
「merge まで進む」であり、クラスタではどちらも誤りになる。

## 1. 立ち上げ

### 1.1 数と名前

- **数は、並行に進められる作業の流れの数で決める。** 触るファイルや仕組みが重なる作業は同じ窓に束ねる
  （`/cluster-lead` §2.2）。流れより多い窓は待機を生み、少ない窓は直列の待ちを生む。
- **手元の負荷が上限になる**（1窓で重い検査と Codex は同時に1本まで。`/cluster-worker` §6）。
- 統括の注意（merge の列と合図）も数を縛る。
- 名前は「統括」と「worker<N>」。

### 1.2 統括の置き場と worker の worktree

- **統括も自分の worktree で動く。** 所有者の本体の checkout は所有者の作業場所であり、そこで branch を切り替え
  ない（保護ブランチの checkout はトリップワイヤ7）。本体から打ってよいのは `git worktree add` だけである。
- **worker の worktree は、起動の時点では活きたリリース線の先頭に detached で置く。** 作業 branch は割り当ての
  ときに worker が切る（`/cluster-worker` §2 の手順1）。切り方は1通りに揃える。

統括は自分の worktree から次を打つ。worktree の置き場は本体の checkout の直下の .claude/worktrees の下で、本体に対しては
fetch と `git worktree add` のほかを打たない（畳むときの §4 の手順4を除く）。

```sh
ROOT=$(dirname "$(git rev-parse --path-format=absolute --git-common-dir)")
BASE=$(make -s base-branch)
test -n "$BASE" || { echo "線を解決できない（fetch を疑う）"; exit 1; }
git -C "$ROOT" fetch origin "$BASE"
git -C "$ROOT" worktree add --detach "$ROOT/.claude/worktrees/<name>" "origin/$BASE"
```

- 線の名前は `make base-branch` で得る。GitHub の既定のブランチは遅れていることがある。
- 昇格が走っている間に `git fetch origin` を全体に打つと、デプロイブランチの ref が「cannot lock ref」で落ちる
  ことがある。要る線だけを fetch する。
- worktree の隔離の下にいる窓からは `git worktree add` が止められる。隔離を抜けて（ExitWorktree の keep）から打ち、
  移るときは EnterWorktree の path で入る。

### 1.3 窓を起動する

- **セッションは worktree の直下で起動する**（`AGENTS.md` *使うコマンド*）。
- 統括が窓を起動する手段を持たないときは、所有者に起動を頼む。頼む文はコマンド一発にまとめる（worktree の
  パスと、貼る最初の指示）。
- 道具の版を上げる前に起動した窓は古い PATH に固定されている。その窓の手元の検証は CI に任せる。

### 1.4 常設の答えを訊く

最初の指示を送る前に、統括は所有者に §2 の表のうち扱いが「常設の答え」の行ごとに1回ずつ訊く（「統括が答える」「所有者のまま」の行は訊かない。停止点とトリップワイヤの行を常設の答えにしない）（AskUserQuestion にまとめてよい）。所有者の答えの
文を、そのまま台帳の常設の答えの節に写す。答えの無い行は常設の答えにしない —— その問いは、出るたびに統括を通して
所有者へ上げる（`/cluster-lead` §3）。

### 1.5 最初の指示

起動した worker へ、統括が1通で送る。

```text
宛先: worker<N>
1. 最初に /cluster-worker を読む。AGENTS.md を読む。
2. 担当: <issue か作業> / worktree: <パス> / 分岐元: <線>
3. 進め方: <impl-issue の4つのモードと Codex のモデル | 計画の承認の要否 | トリアージだけ>
4. 所有者の常設の答え: <§2 の表のうち、所有者がこのクラスタで答えた行。無ければ「無し」>
5. 統括からの上書き: <モデルの割り当て、この回だけの制約。無ければ「無し」>
6. 報告は /cluster-worker の形で統括へ。
```

- 上書きと所有者の当面の指示は、所有者の文をそのまま添える（要約すると条件節が落ちる）。台帳にも写す。

### 1.6 窓の間の連絡

- 窓どうしは、Claude Code のセッション間のメッセージで連絡する。生きている窓の一覧で名前を確かめ、その名前宛てに
  送る。**返事は、受けたメッセージの from をそのまま宛先にする。**
- 1行目で要件が分かるように書く。worker から統括へは「#<PR か issue の番号>（worker<N>）: <要件>」で始める。
- メッセージが届かない（窓が一覧に無い、送信が失敗する）ときは、所有者に、その窓へ文を貼ってもらう。
- 宛先には窓の名前を使う。一方、セッションの名前や ID を**リポジトリ（PR・issue・commit・文書）に書かない**
  —— 名前は窓の間の宛先であって、公開の面に残すものではない。例外は、ハーネスが commit と PR に付けるよう指示する
  帰属の行で、その指示どおりに付ける。

### 1.7 台帳を開く

統括は記録のファイルを1つ持つ（統括の worktree の `tmp/` の下。gitignore 済み）。時刻つきで追記する。

| 節 | 中身 |
| --- | --- |
| 担当 | 窓・worktree・branch・担当の issue と PR・状態 |
| 常設の答え | 所有者が答えた §2 の行と、その原文 |
| 合図の台帳 | 窓・待っている出来事・その後に始めること |
| 決定 | 下した判断と、その出どころ |
| 所有者の段 | 所有者に渡した手作業と、その結果 |

立ち上げが済んだら、統括は `/cluster-lead` を読んで回し始める。

## 2. 所有者の常設の答え

既存のスキルと `AGENTS.md` は、いくつかの場面で利用者に訊く。worker の窓で訊くと、問いは所有者に届き、答えを
待つ間は窓が止まる。窓が何本も並べば、問いも窓の数だけ届く。そこでクラスタでは、**所有者がその問いに一度だけ
答え、統括がその答えを最初の指示（4行目）と台帳に記録する。** 規則そのもの（`AGENTS.md`、各スキルの手順）は
変わらない —— 変わるのは、誰がいつ答えるかだけである。

- **常設の答え**: 所有者がクラスタで一度答えた。worker はその問いを出さず、答えで進める（flag で渡せるなら flag で）。
- **統括が答える**: worker は問いを統括へ出し、統括の答えで進める。
- **所有者のまま**: 統括を通して所有者へ上げる。

| スキル・段 | 問い | クラスタでの扱い |
| --- | --- | --- |
| `/impl-issue` 停止1（Step 0） | 4つのモードと Codex のモデル | 統括が答える（最初の指示の3行目） |
| `/impl-issue` 停止2（Step 3） | 計画の承認 | 統括が答える（どの計画も）。計画が停止点に当たるときだけ所有者のまま |
| `/impl-issue` 停止3（Step 4） | 止めるトリップワイヤ | 所有者のまま |
| `/impl-issue` 停止4（Step 7）と `AGENTS.md` *レビューの段取り* | どのレビューのスキルを走らせるか | 常設の答え: `/impl-review` と `/test-review` の両方。省くときの形は `/cluster-worker` §5 |
| `/impl-issue` 停止5（Step 8） | ゲートが落ちたときの扱い | 常設の答え: worker が原因を読んで直す |
| `/impl-issue` 停止5（Step 8） | merge そのもの | 常設の答え: worker は merge せず「merge 可」を返し、統括が `/cluster-lead` §4 の照らしを通して merge する |
| `/commit` Step 1 | 現在の branch の PR が merge 済み | 常設の答え: リリース線から新しい branch を切る |
| `/commit` Step 4 | 分け方の承認 | 常設の答え: worker の案で commit し、分け方を報告に書く |
| `/commit` Step 5 | 失敗からの戻し方 | 統括が答える |
| `/commit` Step 6 | （問いではない）hook の全体の一括 | 所有者の常設の指示で走らせない。各 commit は `/commit` 自身の仕組みどおり `--no-verify` で作られ、全体の検査は CI に置く。手元は変更箇所だけ（`/cluster-worker` §6） |
| `/impl-review` Step 0 | 範囲、reviewer のモデル、Codex のモデル | 常設の答え: 範囲はリリース線との差分（応答の回は `<最後のレビューの commit>...HEAD`）、モデルは `.claude/skills/cluster-worker/references/review.md` §2、Codex のモデルは `--codex-model` で渡す |
| `/test-review` First Step（Resolve Scope） | 範囲、Codex のモデル（reviewer のモデルの問いは無い） | 常設の答え: 範囲はリリース線との差分（応答の回は同上）、Codex のモデルは `--codex-model` で渡す |
| `/submit-pr` Step 1 | push の前のレビューの申し出 | 常設の答え: レビューは push の前に済んでいる（`/cluster-worker` §2）ので、進める |
| `/submit-pr` Step 2 | 新しい PR の base | 常設の答え: 活きたリリース線 |
| `/submit-pr` Step 2 | この branch の PR が MERGED・CLOSED | 統括が答える |
| `/submit-pr` Step 5 | 題・本文・push の承認（新しい PR を作るときと、既存の PR へ CI の直しなどを push するときの両方） | 常設の答え: worker が自分の feature branch へ push して PR を作る・更新する |
| `/submit-pr` Step 9 | PR の後のレビューの申し出 | 常設の答え: 走らせない（レビューは済み、記録は本文） |
| `/impl-issue` Step 9 | merge の後の引き継ぎのコメントと issue の close | 統括が答える: 統括が merge を知らせたら、worker が引き継ぎのコメントを書く。issue を閉じるのは統括で、merge 可の報告の判定（完了・一部・保留）に従う（`.claude/skills/cluster-lead/references/merge-and-promotion.md` §5） |
| 昇格の承認（開いて merge する） | どの env の昇格を統括に任せるか | 既定は所有者のまま。所有者が答えた env と条件だけを常設の答えにする（`/cluster-lead` §5） |
| `/settle-comments` Step 0 | 範囲と適用の形 | 常設の答え: `--apply` と、範囲（リリース線との差分で変わったファイル）を引数で渡す |
| `AGENTS.md` *停止点* | amend の後の既存の PR への push ほか、停止点の全部 | 所有者のまま |

- **常設の答えは、所有者がそう答えたクラスタの中でだけ効く。** 最初の指示の4行目に載っていない行は、統括へ出す。
- **クラスタに属さない単独の窓は、元のスキルの手順どおりに訊く。** 常設の答えを単独の窓へ持ち出さない。
- 所有者が答えを改めたら、統括が全 worker へ原文で伝え、台帳を直す。

## 3. 増員と減員

- **増員**: 1.2・1.3・1.5 を、足す窓の分だけ繰り返す。台帳の担当の節に行を足す。
- **減員**: §4 で畳む。担当の途中の作業は、別の窓へ引き継ぐか、PR の状態を台帳に書いてから畳む。

## 4. 畳む（統括の手順）

worktree を外すと、その中の gitignore された `tmp/`（計画、レビューの記録、Codex の出力）も消え、戻せない。
merge 済みで更新が古くても、別の作業の記録の置き場になっていることがある。

1. **生きている全窓に問い合わせる**（busy も idle も）。外す一覧を見せ、「ここに残したい記録はあるか」を訊く。
   **全窓が答えるまで、何も外さない。**
2. 同じ回でノウハウの回収を頼む（`/cluster-lead` §9）。窓が閉じると、その文脈のノウハウは失われる。
3. **各 worker に、片付けの前の段を指示する。** 手順は `/cluster-worker` §10 が持つ（記録を本体の checkout の
   `tmp/worktree-records/<worker 名>-<worktree 名>/` へ写す、外してよいことを確かめる、compose の network を消す、
   報告する）。worker はこのスキルを起動しない。
4. 報告を受けたら、統括が自分の worktree から、その worker の worktree と branch を外す。worker は自分の worktree の中に
   いるので、自分で外せない。

   ```sh
   ROOT=$(dirname "$(git rev-parse --path-format=absolute --git-common-dir)")
   BASE=$(make -s base-branch)
   git -C "$ROOT" fetch origin "$BASE"
   git -C "$ROOT" worktree remove "$ROOT/.claude/worktrees/<name>"
   git -C "$ROOT" merge-base --is-ancestor <branch> "origin/$BASE" && git -C "$ROOT" branch -D <branch>
   ```

   `worktree remove` が「modified or untracked files」で断ったら、`git -C <worktree> status --short --ignored` で中身を
   確かめる。残っているのが未追跡の道具の作業場所（`.mise/` など）と写し終えた `tmp/` だけなら `--force` で外す。
   それ以外が残っていれば外さず、worker に返す。`branch -d` が「not fully merged」で拒むのは HEAD に入っていないだけの
   ことがあるので、線の祖先であることを確かめてから `-D` で消す。
5. 台帳の担当の節から行を外し、畳んだ時刻を書く。窓を閉じるのは所有者である。

## Definition of Done

- 各 worker に worktree と最初の指示があり、各窓が次に読むスキルを知っている。
- 統括の台帳に、担当・常設の答え・合図・決定・所有者の段の節がある。
- 畳んだ worktree について、全窓の答え、記録の写し、worker からの片付けの報告が揃っている。
