> このファイルは `merge-and-promotion.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# merge の列と昇格（統括）

`/cluster-lead` §4・§5 の詳細である。merge と昇格の規則そのもの（検証が失敗した PR を merge しない、昇格の見込みとの
照合）は `AGENTS.md` *Git 規約* と ADR-0601 決定10 が、昇格の PR の merge の手順は `.github/workflows/README.md` の
「apply の job」の節が持つ。ここに書くのは、複数の PR を統括がまとめて流すときの手順である。

**make の target は `make ai-<target>` で呼ぶ**（`AGENTS.md` *使うコマンド*）。ai- は成功のとき何も出さないので、所見・
件数・最後の判定の行・出力されたコマンドは `tmp/ai-logs/<target>.txt` から読む。出力そのものが値になる target
（`make base-branch` など）は素で呼ぶ。

統括は、この手順を自動にする補助のスクリプトをリポジトリの外（自分の worktree の `tmp/` の下など）に持ってよい。
スクリプトに頼るときも、下の照らしを落とさない。

## 1. 「merge 可」を列に入れる前の照らし

worker の報告を信じて列に入れない。読み直す。

```sh
gh pr view <PR> --json headRefOid,headRefName,mergeStateStatus,baseRefName,body,closingIssuesReferences,isDraft,mergeable
gh pr checks <PR> --json name,state,link
```

- **head の SHA が報告と一致する。** 違えば worker が後から push している。新しい head で報告し直させる。
- **base が活きたリリース線である**（`make base-branch`）。違えば列に入れない。次の線を切った直後に古い線へ残った PR は
  §4 で付け替え、それ以外の base は所有者に上げる。昇格の PR は §3 に従い、この項に当てない。
- **CI は取り直した一覧で読む。** 緑の数え方（取り消した sibling の run の扱いを含む）は `/cluster-worker` §3 が持つ。
- **宣言の必須がその PR で報告されている。** PR の base が古いと、その後に足された検査が走っていない。いまの線の
  `.github/settings/checks.json` の検査の名前と、PR の check の名前を突き合わせる。path で選ばれずに skip されたものと、
  存在しないものを分ける。欠けていれば worker にリリース線を取り込ませる。
- **PR を閉じて開き直しても、merge ref は古い base のままのことがある**（`gh run rerun --failed` も同じ SHA）。base の
  側の直しを当てにするなら、取り込んだ新しい head を push させ、job のログの checkout の行
  （`Merge <head> into <いまの線の head>`）で確かめる。開き直しは run の無い head に CI を起動するためだけに使う。
- **レビューの記録。** 本文に impl と test のレビューの記録（範囲・モデル・所見の扱い）が分かれてある。test の
  `対象なし` で足りるのは、差分にテストの変更が無いときだけである。小さくない変更を省いたものは、所有者の答えがその節に
  要る。省いたものは
  「省略と見積もり」の節の形でだけ受ける（`/cluster-worker` §5）。最後のレビューの後に足した commit（CI の直し、取り込みの
  解き方を含む）がレビューされている。取り込みや衝突の解消で機能・テストの意味を変える直しを積んでいたら、その直しだけを
  レビューに掛けさせてから merge する。記録が無ければ列に入れない。merge 済みで記録が無いものは事後レビューに回す。
- **PR の bot のコメントを読む。** Trivy ほかの道具は所見を check でなくコメントにだけ出すことがある
  （`.github/workflows/trivy-fs.yaml`）。
- **公開の文面**（`/cluster-worker` §7）。決定の出どころの字面
  （`.claude/skills/cluster-lead/references/decisions-and-owner.md` §2）。
- **状態の読み違いを避ける。**
  - worker の PR は merge まで draft である。draft でも CLEAN と出ることがあるので、draft かどうかは `isDraft` で読む。
    draft であることだけを理由に PR を返さない。draft は検査と衝突の有無で判断し、ready にした後で状態を読み直す
    （§2.3）。
  - admin への昇格の PR で draft を ready にした直後の BLOCKED は、ready で走り直す必須の検査の実行中であることが多い。終わるのを待つ。code
    owner の承認を頼まない。
  - Dependabot の PR は code owner の承認が無いと CLEAN にならない。検査を通してから所有者に承認を頼む。統括が代わりに
    承認しない。Dependabot の PR へ worker が push すると、所有者の承認は外れる。
  - push の直後の `mergeStateStatus` は UNKNOWN を返すことがある。間を置いて読み直す。

## 2. 列を流す

### 2.1 昇格が走っていないか

昇格の merge は、確かめた head に固定して行う。昇格の最中に線へ merge すると、走っている昇格が先頭の移動で止まり、
開き直しになる。**merge の前に、昇格が走っていないかを見る。** 走っていれば merge 可を受け取って並べるだけにし、昇格の
終わりを待つ。見るものは2つで、どちらかが在れば昇格の最中である。

```sh
gh pr list --base <デプロイブランチ> --state open --json number,headRefOid   # デプロイブランチごとに
gh run list --workflow terraform-apply-<env>.yaml --limit 5 --json status,createdAt   # admin は terraform-apply.yaml。completed でないものを見る
```

統括が自分の補助で昇格を回しているなら、その仕掛けが走っていないかも見る。

### 2.2 重ねた木で掛ける

1本ずつ取り込み直して CI を待つと、本数分の CI の待ちが直列に積もる。代わりに、列の PR を手元で重ねて、組み合わせで
壊れるものを merge の前に見つける。

1. 活きたリリース線の先頭から、使い捨ての木（統括の worktree の下の detached の worktree か、`git archive` の写し）を作る。
   この木から push しない。
2. 列の PR の head を順に merge する。衝突した PR は列から外し、worker に取り込みを頼む。**理由が何でも、列から PR を
   抜いたら、その後に merge すると本文に書いた PR も抜き、残りだけで重ねた木を作り直す** —— 依存する PR が単独でも
   検査を通ることがあり、検査では順の誤りが見つからない。
3. 重ねた木で、生成物と宣言の検査を掛ける。

   ```sh
   make ai-makefiles-readme-check ai-agent-rules-check ai-egress-check ai-skill-lint ai-versions-check RUNNER_MODE=host
   ```

   ai- は失敗のときだけログの場所を出す。所見を読むときは `tmp/ai-logs/` の下のログを読む。
4. 昇格の受付の互換（ADR-0603 決定50）も、重ねた木で照らす。PR ごとの `promotion-compat` の緑は、その PR が単独で入った
   ときの判定である。GitHub の `pull/<N>/merge` は古い base のままのことがあるので、照らす木には使わない。
   `make promotion-compat-check` は CI の入口だが、入力を環境変数で渡せば手元でも走る（入力の正本は
   `scripts/release/promotion-compat/main.go` の説明）。各デプロイブランチの先頭は `refs/remotes/origin/<branch>` から読み、
   自分では fetch しないので、先に fetch する。

   ```sh
   git fetch origin <各デプロイブランチ>
   BASE_SHA=<線の先頭の SHA> MERGE_SHA=<重ねた木の最後の merge の SHA> make ai-promotion-compat-check RUNNER_MODE=host
   ```

   各デプロイブランチの先頭の scripts を build するので重い。1窓で同時に1本の上限に数える。
5. **判定は終了コードで読む。** 出力をファイルに落とし、rc を見てから merge へ進む。`check | tail -2 && merge` の形は、
   pipefail が無いと tail の終了コードを見るので、落ちても merge が走る。

### 2.3 続けて merge する

- 取り込み直しなしで続けて merge する。リリース線は strict でない。CI が終わっていない PR は待ち、fail か
  衝突した PR は飛ばして worker に返す。衝突は `mergeable` の CONFLICTING で読む。draft が CLEAN・UNSTABLE か
  どうかは、ready にした後（下）でだけ判定する。その時点でどちらでもない PR も、飛ばして返す。ただし、取り消された sibling の
  run の行だけで BLOCKED の PR は、統括がその run を走らせ直す（`/cluster-worker` §3）。
- **merge の直前に PR を読み直し、照らした head に固定して merge する。** `--match-head-commit` が固定するのは head だけで、
  照らした後の base の付け替えは止めない。ruleset が許す merge の方式は merge だけである
  （`.github/settings/rulesets/common.json`）。

  ```sh
  gh pr view <PR> --json headRefOid,headRefName,baseRefName,isDraft
  ```

  head、head のブランチ名、base を §1 で読んだものと比べる。3つとも一致したときだけ、draft を ready にし（draft でない PR
  では飛ばす）、状態を読み直す。

  ```sh
  gh pr ready <PR>
  gh pr view <PR> --json headRefOid,mergeStateStatus
  ```

  CLEAN か UNSTABLE なら、merge を別のコマンドとして打つ。

  ```sh
  gh pr merge <PR> --merge --match-head-commit <照らした SHA>
  ```

  - base か head のブランチ名が照らしたときと違えば、新しい base が別の `release/*` でも §1 に戻す。重ねた木は、前の base で
    作ったものである。
  - `headRefOid` が動いていれば、新しい head で worker に報告し直させる。
  - ready にした後で merge できなければ、draft に戻して（`gh pr ready <PR> --undo`）から worker に返す。
- **リリース線宛ての PR の検査の起動の条件に `ready_for_review` を足さない。** merge の直前に draft を ready にするたびに、
  すべての検査が走り直し、終わるまで merge が止まる。draft かどうかを読むのは、admin への昇格の受付
  （`.github/workflows/deploy-gate-admin.yaml`）だけである。
- **同じ宣言の隣り合う行を消す PR どうしは、必ず衝突する。** 同じ束に入れない。1本を merge し、次の PR の worker に線を
  取り込ませてから、その PR を merge する。
- 先に merge した PR と衝突して DIRTY になった PR は、worker に取り込みを頼み、次の束に入れる。
- GitHub の GraphQL の一時的な失敗で飛んだ PR は、次の束に入れ直す。
- 別の PR の merge を前提にする PR は、本文の順に従って後ろに置く。新しい決定で順の縛りの理由が消えたら、順を見直す。

## 3. 昇格

### 3.1 承認

- 昇格の承認者は所有者である。所有者が常設の答えで統括に委ねた範囲だけ、統括が開いて merge する。所有者の不在中は、
  離れる前に承認された env だけ（`/cluster-lead` §8）。
- 見込みに無い変更（destroy を含む）と取り消せない変更は、委任があっても merge の前に所有者へ止める（ADR-0601 決定10）。

### 3.2 束ねる

- merge は届くたびに済ませ（後続の worker が新しい線から切れる）、昇格は区切りで1回にまとめる。
- 昇格する commit は、その commit の線の検証（`line-gate`）が成功してから固定する（`docs/setup/release.md`）。
- 見込み（plan の行）は、束に入った各 PR の plan の job の行を root ごとに足し合わせる。同じ resource を2つの PR が触る
  など足し算が成り立たないときは、その env を止めて確かめる。見込みの数は古い base の PR の plan を足すので膨らみやすい。
  実際の plan が少ないこと自体は止める理由にしない。destroy と、見込みに無い resource が出たら止める。
- 当てる順が決まっている変更は、普通の束と分け、順の昇格で流す。
- 受付が読む宣言の形を足す変更（ADR-0603 決定52）は、受付のコードの変更を先に全 env へ昇格させ、その後に宣言を足す
  PR を merge する。

### 3.3 開いて、merge する

env を持つデプロイブランチへの昇格は並行に回す（env ごとに別のアカウントへの apply で、互いを待つ理由が無い）。
env ごとに次を行う。

1. 昇格の PR を開く（例は `docs/setup/bootstrap.md` 段5）。本文に見込み（plan の行と変わる resource）を書く。

   ```sh
   gh pr create --base <デプロイブランチ> --head <リリース線> --fill
   ```

2. 必須検査が緑になり、plan の行と変わる resource の一覧が見込みと一致するかを見る。
3. 宛先ごとの追加の照らし: prd は `make ai-promotion-order-check PR=<番号> HEAD=<SHA>`（ADR-0603 決定43。最後の行が
   `promotion-order: verdict accept` のときだけ進む）、admin は `make ai-promotion-lock-merge-check PR=<番号> HEAD=<SHA>`
   （ADR-0603 決定40-42。0 のときだけ進む）。ai- で呼んだときは、判定の行を `tmp/ai-logs/` の下のログから読む。
4. `git fetch origin` の後で `make ai-promotion-source-check PR=<番号> HEAD=<SHA>` を打つ。0 のときだけ進み、**それが最後に
   出す merge のコマンド**（`gh pr merge <番号> --repo <owner/name> --merge --match-head-commit <SHA>`）で merge する。
   ai- で呼んだときは、そのコマンドを `tmp/ai-logs/promotion-source-check.txt` から読む。
5. merge の後に `git fetch origin` を打ち、`make ai-promotion-reporter-check PR=<番号> HEAD=<SHA>` を打つ。落ちたら次の昇格を
   止める。
6. apply の進み具合は、宛先の env の apply の workflow の run で見る。

   ```sh
   gh run list --workflow terraform-apply-<env>.yaml --branch <デプロイブランチ> --event push --limit 3
   ```

   admin は `terraform-apply.yaml`。判定は run の conclusion と job の結論で読む。

### 3.4 止まったとき

- **見込みと違う env だけ止めて諮る。** 他の env は止めない。
- 昇格の途中で線へ merge して先頭が動いたら、開いたままの古い昇格の PR を閉じてから開き直す（同じ宛先に open な PR が
  残ると受付が通らない —— ADR-0603 決定46）。
- 昇格の途中の一時的な失敗は、`gh run rerun --failed` の後に、その env だけ進め直す。
- apply の失敗の全文は CI の role しか読めないことがある。原因は CloudTrail の拒否のイベントで探す（統括が read-only で
  引くか、権限の要る読み取りなら所有者の段）。権限の更新の数秒後の AccessDenied は反映の遅れで、失敗した job の走らせ
  直しで通る。走らせ直しも落ちるなら権限の不足である。
- admin の apply の失敗の後の回復の承認（所有者が起動する workflow）は、エージェントが起動しない。所有者にコマンドを
  1つにして頼む。
- 宣言の許可を使う変更（removed・forget など）は、apply の直後に許可が state と食い違い、無関係の PR の plan まで落とす
  ことがある。許可だけを外す小さい PR を先に用意させ、昇格の終わりと同時に merge する。

## 4. タグと線

- **リリースノートの PR を merge したら、タグが打たれるまで他の PR を merge しない。** ノートに載らない変更が版に入る。
  入れてしまったら、ノートを足す PR を挟む。
- タグは `make tag-patch`・`make tag-minor`・`make tag-major`・`make tag-version` で、`NEXT=` を渡すと次の線まで切る。
  手順の正本は `docs/setup/release.md`。所有者が打つときは、先に手元の木を origin の線に揃えてもらう。
- **タグを打ったら、間を置かずに次の線を切る。** 線ができるまでリリース線へ merge しない。線を切る前に、旧い線の
  未昇格の merge を production まで昇格させる。
- 線ができたら、open な PR を `gh pr edit <PR> --base <新しい線>` で付け替え、worker に新しい線の取り込みと CI
  （`promotion-compat` を含む）を頼む。宛先を変えただけでは merge ref は古い base のままである。
- 統括の補助のスクリプトが線の名前を決め打ちしていたら、線を切った後に直す。
- **日付の縛りを疑う。** 日付が本当に要る操作（取り消せない予約など）と、それに乗せただけの操作を分ける。版のタグを
  日付に縛らない。

## 5. merge の後

- **issue を閉じるのは統括である**（`/cluster-bootstrap` §2 の `/impl-issue` Step 9 の行）。閉じるキーワードが効くのは、
  base が既定のブランチのときだけである。merge の後に issue の状態を読み、merge 可の報告の判定が完了で、まだ開いていれば
  completed で閉じて根拠をコメントする。判定が一部・保留なら閉じない。引き継ぎのコメントは、merge を知らされた worker が書く。
- 傘の issue や後続の作業が残る issue が、件名の `Fix: #N` や commit の本文の `Closes #N` で閉じてしまったら、開き直して
  コメントする。
- 合図の台帳を照らし、merge したらすぐ、渡した worker に `merge 済` を返す。worker はその返事で merge の時刻を打刻する。
  昇格の結果は別に知らせる。
- 新しく起票された issue を棚卸しして振り分ける（`/cluster-lead` §2.2）。

## 6. 待ちの仕掛け

背景のコマンドで merge や昇格の終わりを待つときの落とし穴である。シェルそのものの癖は
`.claude/skills/cluster-worker/references/checks.md` §8 が持つ。

- **待ちは1本の直列にする。** 待ちを別の待ちのコマンド行の引数に結び付けない。並べ替えるときは、後ろの待ちを先に全部
  止めてから起動し直す。止める前に、その待ちがもう merge していないかを `gh pr view --json state` で確かめる。
- `pgrep -f` で照らす名前を、待ちのコマンド行そのものに書かない。自分に当たり、条件が成り立たないまま待ち続ける。照らす
  名前はスクリプトのファイルの中にだけ置き、PR の状態は `gh pr view --json state` で見る。
- 背景の Bash の中で `&` を使わない。仕掛けが切り離され、終わりの知らせが来ない。
- CI を待つ仕掛けは head の SHA で止める。push で head が動いたら、新しい head で立て直す。

## 7. 環境

- リポジトリ設定や environment を一時的に変えたら、作業の直後と次の merge の前に、実態の required の context を宣言と
  diff し、件数と名前を確かめる。保護の迂回の資格情報を CI や手元の補助に置かない。
- 手元の docker の network が溜まると（`all predefined address pools have been fully subnetted`）、pre-push の秘密の走査が
  落ちる。worker の片付けで compose の network を消させ、prune は所有者の承認の後にだけ行う。
- 道具の版を上げる PR が線に入ったら、ホストの道具は統括が整える。worker は install も uninstall もしない。
