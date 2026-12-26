> このファイルは `local-promotion.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# 昇格、タグと線（統括）

merge の作業のうち、このリポジトリに固有の部分である（`/cluster-lead` §5）。昇格の規則そのもの（昇格の見込みとの照合）は
`AGENTS.md` *Git 規約* と ADR-0601 決定10 が、昇格の PR の merge の手順は `.github/workflows/README.md` の「apply の job」の節が
持つ。make の target の呼び方は `local.md` *検査と負荷*（`local.md` は `.claude/skills/cluster-bootstrap/references/local.md`）。

## 1. 昇格が走っていないか

昇格の merge は、確かめた head に固定して行う。昇格の最中に線へ merge すると、走っている昇格が先頭の移動で止まり、
開き直しになる。**merge の前に、昇格が走っていないかを見る。** 走っていれば merge 可を受け取って並べるだけにし、昇格の
終わりを待つ。見るものは2つで、どちらかが在れば昇格の最中である。

```sh
gh pr list --base <デプロイブランチ> --state open --json number,headRefOid   # デプロイブランチごとに
gh run list --workflow terraform-apply-<env>.yaml --limit 5 --json status,createdAt   # admin は terraform-apply.yaml。completed でないものを見る
```

統括が自分の補助で昇格を回しているなら、その仕掛けが走っていないかも見る。

## 2. 承認

- **昇格の承認者は所有者である。** 所有者が常設の答えで統括に委ねた範囲（`local.md` *常設の答えに足す行* の昇格の
  行。既定は所有者のまま）だけ、統括が開いて merge する。見込みに無い変更（destroy を含む）と取り消せない変更は、委任があっても merge の前に所有者へ
  止める（ADR-0601 決定10）。
- 所有者の不在中は、離れる前に承認された env だけ（`/cluster-lead` §8）。

## 3. 束ねる

- **merge は届くたびに済ませ（後続の worker が新しい線から切れる）、昇格は区切りで1回にまとめる。** 区切りは、入れたい PR 群が揃ったとき、所有者が離れる前、
  差分の出る PR が入ったとき。待ちは回数×1回の費用×直列で積み上がる。
- 昇格する commit は、その commit の線の検証（`line-gate`）が成功してから固定する（`docs/setup/release.md`）。
- 見込み（plan の行）は、束に入った各 PR の plan の job の行を root ごとに足し合わせる。同じ resource を2つの PR が触る
  など足し算が成り立たないときは、その env を止めて確かめる。見込みの数は古い base の PR の plan を足すので膨らみやすい。
  実際の plan が少ないこと自体は止める理由にしない。destroy と、見込みに無い resource が出たら止める。
- 当てる順が決まっている変更は、普通の束と分け、順の昇格で流す。
- 受付が読む宣言の形を足す変更（ADR-0603 決定52）は、受付のコードの変更を先に全 env へ昇格させ、その後に宣言を足す
  PR を merge する。束に混ぜない。

## 4. 開いて、merge する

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

## 5. 止まったとき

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

## 6. タグと線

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

## 7. 昇格の PR の状態の読み方

- admin への昇格の PR で draft を ready にした直後の BLOCKED は、ready で走り直す必須の検査の実行中であることが多い。終わるのを
  待つ。code owner の承認を頼まない。
- draft かどうかを読むのは、admin への昇格の受付（`.github/workflows/deploy-gate-admin.yaml`）だけである。
