# ops-ledger 手順書

## 1. 設定の概要

log-archive のアカウントに、ops-migrate の記録の Bucket と鍵（[`usecases/ops-ledger/README.md`](../../usecases/ops-ledger/README.md)）を置き、各 env の ops-migrate の role が記録を読み書きできる状態にする（[ADR-0606](../adr/0606-out-of-band-aws-operations.md) 決定12・16）。記録の Bucket は log-archive の workload root（`env/log-archive`）が作る。各 env の ops-migrate の role は、その env の identity root（deployment-identity）が作る（[deployment-identity/ADR-0201](../../usecases/deployment-identity/docs/adr/0201-enumerated-permissions.md) 決定24）。

鍵の Key Policy は ops-migrate の role を名指し、log-archive のほかの env の role の IAM policy は鍵の完全な ARN を名指す。そのため、apply を次の順に分ける。

| 段 | 何を apply するか | 何が整うか |
| --- | --- | --- |
| identity の段1 | 6つの env の identity root（`ops_ledger_key_lookup = false`） | ops-migrate の3つの role。鍵の文は無い |
| 記録の Bucket | log-archive の workload root（CI の昇格の apply） | 記録の Bucket・鍵・alias・アクセスログ。Key Policy が各 env の role を名指す |
| 手元の経路の記録の Bucket | log-archive の workload root（CI の昇格の apply） | 手元の経路（ADR-0606 決定19）の記録の Bucket（`<project>-log-archive-ops-local`）・鍵・alias・アクセスログの配送元。Key Policy と Bucket Policy は各 env の break-glass の role だけを名指す |
| identity の段2 | admin・security・dev・stg・prd の identity root（`ops_ledger_key_lookup = true`） | 各 role の IAM policy が、alias から引いた鍵の完全な ARN を名指す。CI の入口の登録簿は、ops の3つの種別の assume の拒否を確かめ始める |
| 最初の plan | dev の ops-plan の起動 | plan の書き込みが、実際の要求で通る（3.5） |

リポジトリの宣言は段2 である（admin・security・dev・stg・prd の identity root の `ops_ledger_key_lookup` が `true`、CI の入口の登録簿の ops の3つの種別が `DeniedAlways`）。記録の Bucket がまだ無いアカウントの組に当てるときは、段1 の宣言（`false` と `DeniedAfterStage2`）に戻してから identity の段1 を apply し、3.3 で段2 に戻す。段2 の宣言のまま記録の鍵の無いアカウントで plan すると、3.3 の 2 と同じ data source のエラーで落ちる。

人が行うのは、各段の apply と、段2 へ切り替える前の確認1つである。エージェントは、どの段の apply も、この手順書の入口も起動しない（[AGENTS.md](../../AGENTS.md) のトリップワイヤ 8）。

| 実施者 | 担当 |
| --- | --- |
| 所有者 | 各段の apply（[`organization-baseline.md`](organization-baseline.md) の 3.14 の手元の入口か、CI の apply） |
| log-archive の読み取りの profile を持つ人 | 段2 へ切り替える前の確認 |
| リポジトリの管理者 | 段2 へ切り替える Pull Request |

前提:

- 6つの env（admin・security・log-archive・dev・stg・prd）の identity root が、ops-migrate の role を持つ形で apply されていること（段1）。GitHub の environment（`<env>-ops-plan`・`-ops-apply`・`-ops-verify`）は、role より前に `make apply-environments` で作られている
- 手元の端末に、IAM Identity Center の `<project>-read-only` の permission set の、log-archive のアカウントの profile が在ること（[`audit-evidence.md`](audit-evidence.md) の前提と同じ profile）
- この手順書の make の入口は読み取りだけである。region を log-archive の workload root の provider の region から読む

## 2. 設定完了後の状態

- log-archive のアカウントに、記録の Bucket（`<project>-log-archive-ops-ledger-<アカウント ID>-<region>-an`）が在り、Object Lock の既定の保持が COMPLIANCE・`env/log-archive/main.tf` の `module "ops_ledger"` の `retention_days` の日数である
- 記録の鍵の alias（`alias/<project>-log-archive-ops-ledger`）が Enabled の鍵を指し、その Key Policy が、記録の書き手と読み手の env（`env/log-archive/main.tf` の local `ops_envs`）のうち log-archive のほかの env のアカウントの root に、その alias を指した `kms:DescribeKey` だけを許す
- admin・security・dev・stg・prd の identity root が `ops_ledger_key_lookup = true` で apply され、ops-migrate の role の IAM policy が記録の鍵の完全な ARN を名指す
- `protect-log-vault` が、記録の Bucket・鍵・alias・配送の変更を、log-archive のアカウントの CI の apply の role の外に拒む（管理アカウントの identity root が当てる。段によらない）
- log-archive のアカウントに、手元の経路の記録の Bucket（`<project>-log-archive-ops-local-<アカウント ID>-<region>-an`）と鍵（alias `alias/<project>-log-archive-ops-local`）が在り、`protect-log-vault` がその Bucket・鍵・alias・配送元の変更も拒む

## 3. 手順

### 3.1 log-archive の workload root で記録の Bucket を作る

1. 段1 の identity root の apply が6つの env のすべてで済み、各アカウントに `<project>-<env>-ci-ops-plan`・`-ci-ops-apply`・`-ci-ops-verify` の role が在ることを確かめる。欠けていると、次の apply で Key Policy か Bucket Policy の書き込みが、名指す主体が無いために落ちる。そのときは、欠けた identity root を apply してから、次の apply を走らせ直す
2. log-archive の workload root を、CI の昇格の apply で apply する。CI の apply の role は `protect-log-vault` の例外である

注意: 手元の apply（break-glass の role）では記録を作れない。既にある `protect-log-vault` の `DenyVaultLogResourcePolicyChange` が、アクセスログの Log Group の resource policy の書き込みを拒む。

### 3.2 段2 へ切り替える前に、記録の鍵と Bucket を確かめる

1. 次の入口が、すべての項目を `✅`・`❌` で出す。1つでも NG なら NG で終わる

   ```sh
   make setup-ops-ledger-stage2-check PROFILE=<log-archive の read-only の profile>
   ```

   - 記録の鍵の alias が、このアカウントの Enabled の鍵を指すこと。alias が無ければ、Key Policy を読まずに NG を出す
   - 鍵の Key Policy の `CrossAccountDescribeKey` の文が、`env/log-archive/main.tf` の local `ops_envs`（`module "ops_ledger"` の `writers`・`readers` をこれから組む）の log-archive のほかの env のアカウントの root のちょうどその集合に、alias を指した `kms:DescribeKey` だけを Allow で許すこと。アカウントは、管理アカウントと、管理アカウントが組織へ共有するアカウントの ID の一覧から引く。一覧に在って `ops_envs` に無い env（閉じる前のアカウントなど）は名指さない
   - 記録の Bucket の Object Lock が有効で、既定の保持が COMPLIANCE・`module "ops_ledger"` の `retention_days` の日数であること

   入口は、資格情報のアカウントが、共有のアカウントの ID の一覧の log-archive であることを先に確かめる。違えば項目を出さずに止まる。出力は項目と env のアカウントの数だけで、アカウントの ID を出さない。

2. 見出しの行（`# log-archive の ops-ledger（identity root の段2 の前の確認）`）と項目の行が出ず、入口が `❌` で始まる診断の1行だけを出して終わったときは、確かめられていない。`module "ops_ledger"` が無いか、`project`・`retention_days`・local `ops_envs` が字面でないか、`writers`・`readers` が local `ops_envs` から組まれていなければ、宣言の形の誤りで止まる。`ops_envs` の env が共有のアカウントの ID の一覧に無ければ、前提の誤りで止まる。aws の失敗なら、資格情報の期限と読み取りの権限（`kms:DescribeKey`・`kms:GetKeyPolicy`・`s3:GetBucketObjectLockConfiguration`・`ssm:GetParameter`・`organizations:DescribeOrganization`）を見てから、1 をやり直す

3. NG なら段2 へ切り替えない。alias か保持の行が NG なら、3.1 の apply が済んでいない。Key Policy の行が NG なら、`env/log-archive/main.tf` の書き手と読み手の env と、共有のアカウントの ID の一覧が食い違っている。どちらが正しいかを確かめ、直した apply の後に 1 をやり直す

### 3.3 段2 に切り替える

1. 段1 の宣言から始めたときは、1つの Pull Request で、次の2つを段2 に戻す（このリポジトリの宣言は既に段2 である）
   - admin・security・dev・stg・prd の identity root（`env/<env>/identity/main.tf`）の `local.ops_ledger_key_lookup` を `true` にする。log-archive の identity root には、この local が無い（鍵の Key Policy が log-archive の role を名指す）
   - CI の入口の登録簿（`scripts/lib/cientry/cientry.go`）の ops の3つの種別（`opsplan`・`opsapply`・`opsverify`）の `AssumeDeniedFrom` を `DeniedAfterStage2` から `DeniedAlways` にする。root の段と登録簿の一致は `TestCheckOpsStage` が見るので、片方だけを変えた Pull Request は go test で落ちる
2. 段2 の宣言の merge の後、admin・security・dev・stg・prd の identity root を apply する（[`organization-baseline.md`](organization-baseline.md) の 3.14 の `make local-plan-<env>-identity`・`make local-apply-<env>-identity`）
   - plan は、alias が無いか、`kms:DescribeKey` が拒まれると、data source のエラーで落ちる。返った鍵が log-archive のアカウントの Enabled の鍵でなければ、postcondition で落ちる。どちらも 3.2 をやり直す

### 3.4 守りの範囲

`protect-log-vault` の記録を守る分（[ops-ledger/ADR-0105](../../usecases/ops-ledger/docs/adr/0105-ledger-config-changed-only-by-ci-apply.md)）は、次を拒まない。

- `sts:AssumeRoot` の root のセッションによる、記録の Bucket の Bucket Policy の解除と設定の変更。Bucket の文は、保管庫と同じく root のセッションを例外にする（回復の経路。organization-baseline/ADR-0101 決定8）
- 管理アカウントの主体の操作（SCP は管理アカウントに効かない）

### 3.5 確かめないこと

plan の role（`<project>-<env>-ci-ops-plan`）の書き込みには、所有者が打てる入口で確かめられない2つの性質が残る。

- `:` を含む key（`<env>/<plan の role の ID>:<実行 ID>/manifest.json`）への `s3:PutObject` が通ること
- 別のアカウントの plan の role の要求で、Bucket Policy の Resource の `${aws:userid}` が、その session の値に置き換わること

記録の Bucket の plan の書き手は、各 env の ci-ops-plan の role だけである。その role は GitHub の OIDC だけを信頼し、`<env>-ops-plan` の environment の job だけが引き受けられる。break-glass の role と read-only の profile は書き手でないので、Bucket Policy の `DenyObjectWriteByNonWriter` が書き込みを拒む。そのため、人が打つ1つの入口では、この2つを実際の要求で確かめられない。

2つは、段2 の後の、dev での最初の ops-plan の起動（[`ops-migrate.md`](ops-migrate.md) の 3.4）で確かめる。それまで、dev のほかの env の ops-migrate の workflow を足さない（dev の workflow だけが在る）。

## 4. トラブルシューティング

| 症状 | 対処 |
| --- | --- |
| 3.1 の apply が、Key Policy か Bucket Policy の書き込みで、policy の主体の誤りとして落ちる | 名指す ops-migrate の role のどれかが無い。6つの env の identity root が段1 で apply されているかを確かめ、欠けた root を apply してから 3.1 をやり直す |
| 3.1 を手元の apply で当てて AccessDenied で落ちる | `protect-log-vault` が break-glass の role を例外にしない。記録の Bucket は log-archive の CI の昇格の apply で作る |
| 3.3 の plan が `kms:DescribeKey` の AccessDenied か NotFound で落ちる | 3.2 をやり直す。3.2 が通るなら、その env の identity root の plan の role と apply-identity の role の `DescribeOpsLedgerKey` の文が、段1 の apply で入っているかを確かめる |
| 管理アカウントの identity root の段2 の plan が、`/<project>/organization-baseline/account-ids` の parameter の `ParameterNotFound` で落ちる | 段2 では、記録の鍵の alias の ARN を組む log-archive のアカウントの ID を、この root が作るアカウントの ID の一覧の parameter から読む。parameter が無いと、admin の workload root と、メンバーアカウントの identity root と workload root の plan も、同じ parameter の読みで落ちる。[organization-baseline の手順書](organization-baseline.md) の 3.19 で parameter を置き直し、昇格の apply で宣言にそろえる |
| 管理アカウントの identity root の段2 の plan が、ops の role の inline policy の precondition（`ops_ledger_key_arn は、…`）で落ちる | アカウントの ID の一覧の parameter の log-archive と、organization-baseline の output の log-archive が違う。parameter は前回の apply の値なので、冒頭のとおりリポジトリの宣言を段1 に戻し（すべての identity root の `ops_ledger_key_lookup` と登録簿を1つの Pull Request で変える。admin だけを戻すと `TestCheckOpsStage` が落とす）、admin の identity root を apply して parameter を書き直してから、3.3 で段2 に戻す |
