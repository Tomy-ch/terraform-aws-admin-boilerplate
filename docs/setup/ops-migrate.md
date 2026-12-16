# ops-migrate 手順書

## 1. 設定の概要

Terraform の宣言の外の AWS の書き込み（[ADR-0606](../adr/0606-out-of-band-aws-operations.md)）を、CI の経路（`ops-migrate-<env>.yaml`）で起動できる状態にし、sandbox で最初の plan から照合までを実際の要求で通す。workflow の形と再実行の扱いは [`.github/workflows/README.md`](../../.github/workflows/README.md) の「ops-migrate の job」が持つ。

在る workflow は `ops-migrate-sandbox.yaml` だけである。ほかの6つの env の workflow は、この手順書の 3.4 の確かめが済み、ADR-0606 が Accepted になった後に足す。それまで、ほかの env の ops の environment は宣言だけが在り、それを使う workflow が無いので、role は引き受けられない。

| 実施者 | 担当 |
| --- | --- |
| 所有者 | environment の適用と突合、secret の配置、workflow の起動と承認 |
| log-archive の読み取りの profile を持つ人 | 記録の Bucket と鍵の値を読んで secret に置く入口の起動 |
| 管理アカウントの profile を持つ人 | ops の environment の `AWS_ACCOUNT_ID` の配置 |

エージェントは、この手順書の入口も workflow も起動しない（[AGENTS.md](../../AGENTS.md) のトリップワイヤ 8）。

前提:

- [`ops-ledger.md`](ops-ledger.md) の 3.3（段2）までが済んでいること。記録の Bucket と鍵が log-archive に在り、各 env の ops-migrate の role の IAM policy が鍵の完全な ARN を名指す
- 手元の `gh` が、対象のリポジトリの管理者として認証されていること（environment と secret を書く）
- 手元の端末に、log-archive のアカウントの `<project>-read-only` の profile と、管理アカウントの profile が在ること

## 2. 設定完了後の状態

- GitHub の environment `<env>-ops-plan`・`-ops-apply`・`-ops-approve`・`-ops-verify` が7つの env に在り、`-ops-apply` と `-ops-approve` の承認者がリポジトリの所有者1人である。`make repo-settings-drift` のずれが0件である
- sandbox の ops の environment に、secret `AWS_ACCOUNT_ID`・`OPS_LEDGER_BUCKET`（plan・apply・照合）と `OPS_LEDGER_KEY_ARN`（照合）が在る
- sandbox で、読み取りだけの移行のファイルの plan・apply・verify が通り、3.4 の5つの性質を確かめている

## 3. 手順

### 3.1 environment を適用して突き合わせる

承認の environment と承認者を足す変更の merge の前に、その変更のブランチで行う。merge の後に行うと、workflow が先に在り、承認者の無い environment が使われうる。

1. environment を適用する

   ```sh
   make apply-environments
   ```

   承認者の記号 `repository-owner` は、リポジトリの所有者の ID に解いて置く。所有者が個人のアカウントでなければ止まる。

2. 突き合わせる。ずれが0件でなければ、merge しない

   ```sh
   make repo-settings-drift
   ```

### 3.2 secret を置く

1. sandbox の ops の environment に、sandbox のアカウントの ID を置く

   ```sh
   make setup-organization-baseline-member-env-secrets PROFILE=<管理アカウントの profile> ENVIRONMENTS=sandbox-ops-plan,sandbox-ops-apply,sandbox-ops-verify REPO=<owner>/<リポジトリ>
   ```

2. 記録の Bucket の名前と鍵の ARN を置く。入口は、log-archive の資格情報で、Bucket の名前を命名の規則から、鍵の ARN を alias が指す Enabled の鍵から読み、値を出力にも引数にも出さずに `gh secret set` の標準入力で渡す。Bucket は3つの environment に、鍵の ARN は照合の environment にだけ置く

   ```sh
   make setup-ops-ledger-env-secrets PROFILE=<log-archive の read-only の profile> ENVIRONMENTS=sandbox-ops-plan,sandbox-ops-apply,sandbox-ops-verify REPO=<owner>/<リポジトリ>
   ```

   在る secret は書かない。置き直すときは `REPLACE=1` を足す。alias が無い、鍵が Enabled でない、鍵が資格情報のアカウントのものでないときは、何も書かずに止まる。

### 3.3 merge して昇格する

1. 変更を merge し、env を持つデプロイブランチへ昇格する
2. sandbox の ops の environment は、env を持つデプロイブランチだけを許す。起動はそのどれかのブランチから行う

### 3.4 sandbox で最初の plan から照合までを通す

移行のファイル（`ops/` の下の JSON。制御ファイル `ops/control.json` を除く）は所有者が選ぶ。

1. plan を起動する

   ```sh
   gh workflow run ops-migrate-sandbox.yaml --ref <env を持つデプロイブランチ> -f mode=plan -f migration=ops/<移行のファイル> -f regions=<region>[,<region>...]
   ```

   job のログの `manifest_key=`・`manifest_digest=`・`manifest_version_id=`・`execution_id=`・`approve_line_digests=` の行を控える。

2. `approve_line_digests=` が空でなければ、再確認の run を起動し、environment `sandbox-ops-approve` の承認を与える。成功した run の ID を控える

   ```sh
   gh workflow run ops-migrate-sandbox.yaml --ref <同じブランチ> -f mode=approve -f execution_id=<execution_id> -f digest=<manifest_digest> -f version_id=<manifest_version_id> -f line_digests="<approve_line_digests>"
   ```

3. apply を起動し、environment `sandbox-ops-apply` の承認を与える。approve の行が無ければ `approve_run_id` を省く

   ```sh
   gh workflow run ops-migrate-sandbox.yaml --ref <同じブランチ> -f mode=apply -f execution_id=<execution_id> -f manifest_key=<manifest_key> -f digest=<manifest_digest> -f version_id=<manifest_version_id> -f approve_run_id=<approve の run の ID>
   ```

   apply の run の re-run は拒まれる。途中で止まったときは、同じ入力で新しく起動する。

4. apply の終わりから15分以上たってから、照合を起動する。照合待ちで落ちたら、同じ入力で起動し直す

   ```sh
   gh workflow run ops-migrate-sandbox.yaml --ref <同じブランチ> -f mode=verify -f execution_id=<execution_id> -f manifest_key=<manifest_key>
   ```

5. この起動で、次の5つの性質を確かめる。どれかが成り立たなければ、ほかの env の workflow を足さない

   - plan が、`:` を含む manifest の key（`<env>/<plan の role の ID>:<実行 ID>/manifest.json`）に書けたこと（[`ops-ledger.md`](ops-ledger.md) の 3.5）
   - 別のアカウントの plan の role の要求で、記録の Bucket の Bucket Policy の `${aws:userid}` が、その session の値に置き換わったこと（同上）
   - 照合の結果に、記録の鍵の KMS の event が所見として残らないこと。S3 が呼んだ event の `userIdentity.invokedBy` が `s3.amazonaws.com` で、鍵の ARN と暗号化コンテキストを持つ
   - apply が、plan と同じ binary の digest で通ったこと（digest が違えば apply は照合の誤りで止まる）
   - apply が、自分の run と再確認の run の承認を `actions: read` の `GITHUB_TOKEN` で読めたこと

## 4. トラブルシューティング

| 症状 | 対処 |
| --- | --- |
| `make apply-environments` が、所有者が個人のアカウントでないと止まる | 承認者の記号は個人の所有者だけを解く（ADR-0603 決定43）。組織の所有するリポジトリでは使えない |
| job が environment の保護で始まらない | 起動したブランチが、env を持つデプロイブランチでない。そのブランチから起動し直す |
| apply が「apply の run の再実行は受けません」で止まる | re-run した。同じ入力で新しく dispatch する |
| verify が照合待ちで落ちる | CloudTrail の配信を待っている。時間をおいて、同じ入力で起動し直す |
| apply か verify が `OPS_LEDGER_*` か `AWS_ACCOUNT_ID` の空で落ちる | 3.2 をやり直す |
