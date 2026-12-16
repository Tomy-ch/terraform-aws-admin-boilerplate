# ops-ledger 手順書

## 1. 設定の概要

log-archive のアカウントに、ops-migrate の記録の Bucket と鍵（[`usecases/ops-ledger/README.md`](../../usecases/ops-ledger/README.md)）を置き、各 env の ops-migrate の role が記録を読み書きできる状態にする（[ADR-0606](../adr/0606-out-of-band-aws-operations.md) 決定12・16）。記録の Bucket は log-archive の workload root（`env/log-archive`）が作る。各 env の ops-migrate の role は、その env の identity root（deployment-identity）が作る（[deployment-identity/ADR-0201](../../usecases/deployment-identity/docs/adr/0201-enumerated-permissions.md) 決定27）。

鍵の Key Policy は ops-migrate の role を名指し、log-archive のほかの env の role の IAM policy は鍵の完全な ARN を名指す。そのため、apply を次の順に分ける。

| 段 | 何を apply するか | 何が整うか |
| --- | --- | --- |
| identity の段1 | 7つの env の identity root（`ops_ledger_key_lookup = false`） | ops-migrate の3つの role。鍵の文は無い |
| 記録の Bucket | log-archive の workload root | 記録の Bucket・鍵・alias・アクセスログ。Key Policy が各 env の role を名指す |
| identity の段2 | log-archive のほかの6つの env の identity root（`ops_ledger_key_lookup = true`） | 各 role の IAM policy が、alias から引いた鍵の完全な ARN を名指す |
| SCP | 管理アカウントの identity root（`organization-baseline` を呼ぶ） | `protect-log-vault` が、記録の Bucket・鍵・alias・配送の変更を、log-archive の CI の apply の role の外に拒む |

人が行うのは、各段の apply と、段2 へ切り替える前の確認1つである。エージェントは、どの段の apply も、この手順書の入口も起動しない（[AGENTS.md](../../AGENTS.md) のトリップワイヤ 8）。

| 実施者 | 担当 |
| --- | --- |
| 所有者 | 各段の apply（[`organization-baseline.md`](organization-baseline.md) の 3.14 の手元の入口か、CI の apply） |
| log-archive の読み取りの profile を持つ人 | 段2 へ切り替える前の確認 |
| リポジトリの管理者 | 段2 へ切り替える Pull Request |

前提:

- 7つの env（admin・security・log-archive・dev・stg・prd・sandbox）の identity root が、ops-migrate の role を持つ形で apply されていること（段1）。GitHub の environment（`<env>-ops-plan`・`-ops-apply`・`-ops-verify`）は、role より前に `make apply-environments` で作られている
- 手元の端末に、IAM Identity Center の `<project>-read-only` の permission set の、log-archive のアカウントの profile が在ること（[`audit-evidence.md`](audit-evidence.md) の前提と同じ profile）
- この手順書の make の入口は読み取りだけである。region を log-archive の workload root の provider の region から読む

## 2. 設定完了後の状態

- log-archive のアカウントに、記録の Bucket（`<project>-log-archive-ops-ledger-<アカウント ID>-<region>-an`）が在り、Object Lock の既定の保持が COMPLIANCE・`env/log-archive/main.tf` の `module "ops_ledger"` の `retention_days` の日数である
- 記録の鍵の alias（`alias/<project>-log-archive-ops-ledger`）が Enabled の鍵を指し、その Key Policy が、log-archive のほかの env のアカウントの root に、その alias を指した `kms:DescribeKey` だけを許す
- log-archive のほかの6つの env の identity root が `ops_ledger_key_lookup = true` で apply され、ops-migrate の role の IAM policy が記録の鍵の完全な ARN を名指す
- 管理アカウントの identity root が apply され、`protect-log-vault` が記録の Bucket と鍵と配送を守る

## 3. 手順

### 3.1 log-archive の workload root で記録の Bucket を作る

1. 段1 の identity root の apply が7つの env のすべてで済み、各アカウントに `<project>-<env>-ci-ops-plan`・`-ci-ops-apply`・`-ci-ops-verify` の role が在ることを確かめる。欠けていると、次の apply で Key Policy か Bucket Policy の書き込みが、名指す主体が無いために落ちる。そのときは、欠けた identity root を apply してから、次の apply を走らせ直す
2. log-archive の workload root を apply する（CI の apply か、[`organization-baseline.md`](organization-baseline.md) の 3.14 の `make local-plan-log-archive-workload`・`make local-apply-log-archive-workload`）

この段は、3.4 の SCP より前に行う。`protect-log-vault` は break-glass の role を例外にしないので、SCP を先に当てると、手元の apply で記録の Bucket と鍵を作れない。

### 3.2 段2 へ切り替える前に、記録の鍵と Bucket を確かめる

1. 次の入口が、すべての項目を `✅`・`❌` で出す。1つでも NG なら NG で終わる

   ```sh
   make setup-ops-ledger-stage2-check PROFILE=<log-archive の read-only の profile>
   ```

   - 記録の鍵の alias が、このアカウントの Enabled の鍵を指すこと。alias が無ければ、Key Policy を読まずに NG を出す
   - 鍵の Key Policy の `CrossAccountDescribeKey` の文が、log-archive のほかの env のアカウントの root（管理アカウントと、管理アカウントが組織へ共有するアカウントの ID の一覧の env）のちょうどその集合に、alias を指した `kms:DescribeKey` だけを Allow で許すこと
   - 記録の Bucket の Object Lock が有効で、既定の保持が COMPLIANCE・`module "ops_ledger"` の `retention_days` の日数であること

   入口は、資格情報のアカウントが、共有のアカウントの ID の一覧の log-archive であることを先に確かめる。違えば項目を出さずに止まる。出力は項目と env のアカウントの数だけで、アカウントの ID を出さない。

2. 見出しの行（`# log-archive の ops-ledger（identity root の段2 の前の確認）`）と項目の行が出ず、入口が `❌` で始まる診断の1行だけを出して終わったときは、確かめられていない。`module "ops_ledger"` が無いか、`project`・`retention_days` が字面でなければ、宣言の形の誤りで止まる。aws の失敗なら、資格情報の期限と読み取りの権限（`kms:DescribeKey`・`kms:GetKeyPolicy`・`s3:GetBucketObjectLockConfiguration`・`ssm:GetParameter`・`organizations:DescribeOrganization`）を見てから、1 をやり直す

3. NG なら段2 へ切り替えない。alias か保持の行が NG なら、3.1 の apply が済んでいない。Key Policy の行が NG なら、`env/log-archive/main.tf` の書き手と読み手の env と、共有のアカウントの ID の一覧が食い違っている。どちらが正しいかを確かめ、直した apply の後に 1 をやり直す

### 3.3 log-archive のほかの env の identity root を段2 に切り替える

1. admin・security・dev・stg・prd・sandbox の identity root（`env/<env>/identity/main.tf`）の `local.ops_ledger_key_lookup` を `true` にする Pull Request を作る。log-archive の identity root には、この local が無い（鍵の Key Policy が log-archive の role を名指す）
2. merge の後、admin・security・dev・stg・prd の identity root を apply する（[`organization-baseline.md`](organization-baseline.md) の 3.14 の `make local-plan-<env>-identity`・`make local-apply-<env>-identity`）。sandbox は、昇格の Pull Request の `apply-sandbox-identity` が apply する
   - plan は、alias が無いか、`kms:DescribeKey` が拒まれると、data source のエラーで落ちる。返った鍵が log-archive のアカウントの Enabled の鍵でなければ、postcondition で落ちる。どちらも 3.2 をやり直す

### 3.4 管理アカウントの identity root で SCP を当てる

1. 3.1 が済んでいることを確かめてから、管理アカウントの identity root を apply する。`protect-log-vault` の拡張は、この変更の後の管理アカウントの identity root の最初の apply で当たる。3.3 の手順2 の admin の apply がそれに当たるので、3.3 を 3.1 の後に行えば、この順は守られる
2. 以後、記録の Bucket・鍵・alias・配送の変更は、log-archive の CI の apply の role だけが行える。手元の apply（break-glass の role）では拒まれる（AccessDenied）

### 3.5 確かめないこと

plan の role（`<project>-<env>-ci-ops-plan`）の書き込みには、所有者が打てる入口で確かめられない2つの性質が残る。

- `:` を含む key（`<env>/<plan の role の ID>:<実行 ID>/manifest.json`）への `s3:PutObject` が通ること
- 別のアカウントの plan の role の要求で、Bucket Policy の Resource の `${aws:userid}` が、その session の値に置き換わること

記録の Bucket の plan の書き手は、各 env の ci-ops-plan の role だけである。その role は GitHub の OIDC だけを信頼し、`<env>-ops-plan` の environment の job だけが引き受けられる。break-glass の role と read-only の profile は書き手でないので、Bucket Policy の `DenyObjectWriteByNonWriter` が書き込みを拒む。そのため、人が打つ1つの入口では、この2つを実際の要求で確かめられない。

2つは、sandbox での最初の ops-plan の起動で確かめる。それまで、ops-plan の workflow を有効にしない。

## 4. トラブルシューティング

| 症状 | 対処 |
| --- | --- |
| 3.1 の apply が、Key Policy か Bucket Policy の書き込みで、policy の主体の誤りとして落ちる | 名指す ops-migrate の role のどれかが無い。7つの env の identity root が段1 で apply されているかを確かめ、欠けた root を apply してから 3.1 をやり直す |
| 3.1 の手元の apply が AccessDenied で落ちる | 3.4 の SCP が先に当たっている。break-glass の role は例外でないので、記録の Bucket の変更は log-archive の CI の apply で当てる |
| 3.3 の plan が `kms:DescribeKey` の AccessDenied か NotFound で落ちる | 3.2 をやり直す。3.2 が通るなら、その env の identity root の plan の role と apply-identity の role の `DescribeOpsLedgerKey` の文が、段1 の apply で入っているかを確かめる |
