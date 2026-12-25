> このファイルは `service-handoff.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# サービス基盤への引き渡しの手順書

## 1. 設定の概要

dev・stg・prd の identity root が払い出した値を、サービス基盤のリポジトリの保護された environment に secret として置く（repository-wide/ADR-0605 決定7）。値は、その env の払い出しの契約の parameter（`/<project>/deployment-identity/service-contract`。同 決定8）から入口が読む。人は値を写さない。

| 実施者 | 担当 |
| --- | --- |
| その env のアカウントの読み取りの profile と、受け側のリポジトリの environment の secret を書ける gh の資格情報を持つ人 | 設定と確認 |

前提は次のとおり。

- その env の identity root の払い出しが apply され、契約の parameter が在ること。その apply が鍵の作成で落ちたときは 3.3 を行う
- 受け側のリポジトリに、environment `<env>-service-plan`・`<env>-service-apply`・`<env>-service-unlock` が在ること。environment の作成は受け側のリポジトリの立ち上げが持つ
- `gh` が受け側のリポジトリへ認証されていること。環境変数 `GH_REPO`・`GH_HOST` が無いこと（在ると入口は書き込まない）

入口は、region を `ENV` の identity root（`env/<ENV>/identity`）の provider の region から読む。

## 2. 設定完了後の状態

- 受け側の3つの environment のそれぞれに、次の secret（plan と unlock は5つ、apply は `AWS_RESOURCE_ROLE_ARN` を加えた6つ）が在り、今回の書き込みで更新されている

  | secret | 値 |
  | --- | --- |
  | `AWS_ACCOUNT_ID` | 対象のアカウントの ID |
  | `AWS_ROLE_ARN` | plan と unlock ではその役割の CI の role の ARN、apply では backend の role の ARN |
  | `AWS_RESOURCE_ROLE_ARN` | apply だけに置く。資源の role（resource）の ARN |
  | `TF_STATE_BUCKET` | 払い出した state Bucket の名前 |
  | `TF_STATE_KEY_ARN` | state の鍵の ARN |
  | `SERVICE_CONTRACT_VERSION` | 払い出しの契約の版 |

- 受け側が置いたほかの secret は変わっていない

## 3. 手順

### 3.1 secret を置く

1. 次の入口を実行する

   ```sh
   make setup-service-handoff-set PROFILE=<その env のアカウントの profile> ENV=<env> REPO=<owner>/<受け側のリポジトリ>
   ```

   - 入口は、資格情報のアカウントの契約の parameter を読み、値の形と互いの一致を検める。アカウント ID が12桁であること、4つの role（plan・backend・resource・unlock）の ARN が同じアカウントと partition の IAM role で、名前がそれぞれ `-<env>-ci-service-<役割>` で終わること、鍵の ARN が同じアカウントの KMS の鍵であること、Bucket の名前がその env の払い出しの state Bucket の名前（鍵と同じアカウントと region、63 字以内）であること、版が正の整数であること。parameter のアカウントが資格情報のアカウントと違えば、書かずに止まる
   - 書く前に、宛先のリポジトリと environment と secret の名前、アカウント ID の末尾4桁を出し、project の名前の入力を求める
   - 16 件を1件ずつ置き、置くたびに更新の時刻が進んだことを読み直して `✅`・`❌` で出す。1件が落ちても残りを試し、落ちた件数で失敗する。出すのは environment と secret の名前と成否だけで、値と gh の出力を出さない
   - 16 件すべてを確かめられたときだけ、最後に確認の基準の時刻を出す。置いた secret の GitHub の側の更新の時刻のうち最も早いもので、手元の時計に依らない。3.2 で使う。1件でも落ちたら基準の時刻を出さないので、原因を直して 3.1 をやり直す

### 3.2 置いたことを確かめる

1. 次の入口を実行する。`SINCE` には 3.1 が出した基準の時刻を渡す（必須）

   ```sh
   make setup-service-handoff-check PROFILE=<その env のアカウントの profile> ENV=<env> REPO=<owner>/<受け側のリポジトリ> SINCE=<3.1 が出した基準の時刻>
   ```

   - 3つの environment のそれぞれに、管理する secret（apply は6つ、ほかは5つ）が在り、どれも `SINCE` 以後に更新されていることを確かめる
   - secret の値は GitHub から読めないので、値の一致は確かめない。受け側の CI は認証の後に照合する（repository-wide/ADR-0605 決定9）。照合の範囲は同 決定9 が持つ

### 3.3 払い出しの apply が鍵の作成で落ちたとき

払い出しを足す昇格では、apply-identity の role に払い出しの管理の policy（`<project>-<env>-ci-apply-identity-service`）を付ける付与と、払い出す鍵の作成が、同じ identity root の同じ apply に入る。鍵の作成は付与の後に置かれる（state-backend/ADR-0002 決定6）が、付けた policy が IAM の評価へ反映される前に鍵の作成へ進むと、その apply は鍵の作成の `AccessDenied` で落ちうる。

1. 失敗した step の診断の行で、拒否された Action が `kms:CreateKey` で、主体がその env の apply-identity の role であることを確かめる。診断の行で足りなければ `make ci-trail PROFILE=<その env のアカウントの読み取り専用の主体の profile> RUN=<run ID> ATTEMPT=<n>` で引く（[bootstrap 手順書](bootstrap.md#look-up-denials-in-cloudtrail)）
2. 付与の成功の時刻を読む。`ci-trail` は失敗した呼び出しだけを出すので、成功した付与は event history から引く

   ```sh
   aws cloudtrail lookup-events --profile <その env のアカウントの読み取り専用の主体の profile> --region us-east-1 --lookup-attributes AttributeKey=EventName,AttributeValue=AttachRolePolicy --start-time <失敗した apply の job の開始の時刻>
   ```

   同じ run の session の、apply-identity の role への `<project>-<env>-ci-apply-identity-service` の付与で、`CloudTrailEvent` に `errorCode` が無いものを探す。見つからなければ手順4へ進む
3. 拒否がその付与の直後なら、反映の遅れの見込みが高い。失敗した run を「Re-run failed jobs」で一度だけ走らせ直す。緑になったら、用意された revert のブランチを消す（[bootstrap 手順書](bootstrap.md#stage-5-ci-apply-failed) の `AccessDenied` の行と同じ扱い）
4. 付与の直後でないか、走らせ直しも同じ拒否で落ちたなら、拒否された Action・主体・理由を読み、権限を直す変更を昇格するか、通知の revert を使うかを決める

鍵が作られた後に落ち、次の plan が払い出しの鍵の置換を示すときは、この節の対象ではない。
