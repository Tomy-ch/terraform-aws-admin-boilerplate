# ops-ledger

Terraform の外の AWS の書き込み（[ADR-0606](../../docs/adr/0606-out-of-band-aws-operations.md)）の行ごとの記録を、書き換えと削除のできない形で保管するユースケース。ログ保管（log-archive）のアカウントに、Object Lock を掛けた S3 Bucket と、記録を暗号化する鍵と、Bucket の S3 サーバーアクセスログの受け口を1組だけ持つ。

## 解決する問題

ops-migrate の承認・試行・行の意図と結果を、保持の期間のあいだ、Bucket Policy と Object Lock が消すことも書き直すことも拒む場所に残す（ADR-0606 決定14・16）。書き手は各 env の ops-migrate の role で、apply の role は自分の env の key の接頭辞（`<env>/`）の下に、plan の role は自分の session の manifest（`<env>/<role の ID>:<実行 ID>/manifest.json`。Bucket Policy の Allow の Resource の `${aws:userid}` で限る）だけに、条件付きの書き込み（`If-None-Match`）で書ける（[ops-ledger/ADR-0102](docs/adr/0102-ledger-bucket-policy.md)）。apply の role は、書く前に承認した manifest と試行の記録を版 ID で読むので、自分の env の記録の一覧と読み取りと復号も持つ。暗号化の header を省くか、記録の鍵を名指した SSE-KMS だけを受ける。記録は小さい（1件が数 KB）前提で、書き手は単一の PutObject で書く。plan の書き手の鍵の許可はデータ鍵の生成だけなので、multipart の書き込みはできない。単一の PutObject はデータ鍵の生成だけを要する（[ops-ledger/ADR-0201](docs/adr/0201-ledger-key.md)）。Bucket・鍵・配送の設定は、SCP が log-archive の CI の apply の role の外から変えさせない（[ops-ledger/ADR-0105](docs/adr/0105-ledger-config-changed-only-by-ci-apply.md)）。

## 実行形態とネットワーク境界

- AWS の上で動く処理は無い。書き手は、各アカウントの CI の ops-migrate の role（と、`writers` の `apply` に渡したときの break-glass の手元の実行）で、どちらも ADR-0606 の経路だけが書く
- 外への egress は無い。Bucket は Public Access Block の4項目をすべて有効にし、ACL を無効にする（`BucketOwnerEnforced`）
- TLS でない要求と、`If-None-Match` の無い書き込みは、Bucket Policy の Deny で拒否する
- サーバーアクセスログは CloudWatch Logs の配送で同じアカウントの Log Group へ送る（[ops-ledger/ADR-0103](docs/adr/0103-server-access-logs-to-cloudwatch.md)）

## 公開契約

| 入力 | 型 | 意味 |
| --- | --- | --- |
| `project` | `string`（英小文字と数字） | 名前の先頭に置くプロジェクトの token |
| `env` | `log-archive` / `sandbox` | 置くアカウントの env の token。log-archive は保持を COMPLIANCE で、sandbox は GOVERNANCE の1日で掛け、sandbox だけ destroy で object を消す（[ops-ledger/ADR-0101](docs/adr/0101-object-lock-retention.md)） |
| `retention_days` | `number`（365 以上 3653 以下の整数、既定値なし） | 記録の各版をロックする日数。log-archive では誰も短縮できない。lifecycle は現在の版を失効させない（非現在の版は、保持の後に lifecycle が消す）。sandbox では使わない |
| `access_log_retention_days` | `number`（365, 400, 545, 731, 1096, 1827, 2192, 2557, 2922, 3288, 3653） | サーバーアクセスログの Log Group の保持日数 |
| `writers` | `map(object({ plan = optional(set(string), []), apply = optional(set(string), []) }))`（key は env の名前、値は IAM role の ARN（path を持ってよい）。1つ以上の env と、各 env に合わせて1つ以上の role。1つの role は1か所だけ。既定値なし） | 記録を書く role。`plan` の role は、その env の自分の session の manifest（`<env>/${aws:userid}/manifest.json`。`aws:userid` は `<role の ID>:<実行 ID>`）だけに、`apply` の role（CI の apply の role と、手元の経路の break-glass の role）は、その env の key の接頭辞 `<env>/` の下に書け、同じ接頭辞の下の版を一覧し（`s3:ListBucketVersions`）、版 ID を添えて読み（`s3:GetObjectVersion`）、復号できる（[ops-ledger/ADR-0102](docs/adr/0102-ledger-bucket-policy.md)・[0201](docs/adr/0201-ledger-key.md)） |
| `readers` | `map(set(string))`（key は env の名前、値は IAM role の ARN。既定は空。書き手と兼ねない） | 記録を読む role。各 role は、その env の key の接頭辞の下だけを、版の一覧と版 ID を添えた読み取りで読める（版を名指さない `s3:GetObject` と `s3:ListBucket` は許さない）。記録の Bucket と同じアカウントの role も受ける（[ops-ledger/ADR-0201](docs/adr/0201-ledger-key.md)） |

| 出力 | 意味 |
| --- | --- |
| `bucket_name` | 記録の Bucket の名前（`<project>-<env>-ops-ledger-<account>-<region>-an`）。Bucket Policy の後に決まる |
| `bucket_arn` | 記録の Bucket の ARN |
| `kms_key_arn` | 記録の鍵の ARN。別のアカウントの書き手と読み手の IAM policy にも、Key Policy と同じ許可が要る（[ops-ledger/ADR-0201](docs/adr/0201-ledger-key.md)） |

## supported / unsupported

supported:

- ops-migrate の行ごとの記録の保管（env ごとの key の接頭辞）
- log-archive での COMPLIANCE の保持と、sandbox での GOVERNANCE の1日の保持（sandbox は、このユースケースの検証のためだけ）
- Bucket の S3 サーバーアクセスログの CloudWatch Logs への配送

unsupported:

| 要求 | 理由 |
| --- | --- |
| log-archive と sandbox 以外のアカウントに置く、複数の Bucket を置く | [ops-ledger/ADR-0001](docs/adr/0001-log-archive-placement.md) |
| ops-migrate のほかの書き手（AWS のサービス、人の直接の書き込み） | [ops-ledger/ADR-0102](docs/adr/0102-ledger-bucket-policy.md) |
| 書き手が object ごとに保持を指定すること、legal hold | Bucket Policy が拒む（同上） |
| リージョン間の複製、MFA delete、event notification | [ops-ledger/ADR-0104](docs/adr/0104-deviations-replication-mfa-delete-notifications.md) |
| storage class の移行 | 記録は小さく、費用の最適化の一意の推奨が無い |
| 記録の Put の、CloudTrail の data event による照合 | ADR-0606 の決定17 の対象外 |

## 所有者

| resource | 所有 |
| --- | --- |
| 記録の Bucket と attachment、Bucket Policy、lifecycle、delivery source と delivery、入力の precondition | [`internal/ledger-bucket`](internal/ledger-bucket/)（Object Lock は `modules/s3` に無いので、Bucket ごとここに置く） |
| 記録の鍵、アクセスログの鍵 | [`modules/kms`](../../modules/kms/README.md) を2回呼ぶ |
| アクセスログの Log Group、resource policy、delivery destination | [`modules/vended-log-group`](../../modules/vended-log-group/README.md) |
| 書き手と読み手の role と、その IAM policy | このユースケースの外（`deployment-identity`。ADR-0606 決定12） |

## 依存するユースケースと判断 Issue

- 書き手と読み手: ops-migrate の role（#1909、`deployment-identity`）。role の ARN を `writers`・`readers` に渡す。Key Policy は主体が在って見えることを求めるので、role を作った後に呼ぶ
- アカウント: log-archive のアカウント。log-archive の workload root（`env/log-archive/`）が呼ぶ。apply の順（identity root の段1、このユースケース、段2 の鍵の文と SCP）は [ops-ledger 手順書](../../docs/setup/ops-ledger.md)
- 統制: `organization-baseline` の SCP `protect-log-vault`。段2 で `protect_ops_ledger` を true にして当てる（[ops-ledger/ADR-0105](docs/adr/0105-ledger-config-changed-only-by-ci-apply.md)）

## 運用

- plan の書き手の manifest の key は、plan の role の ID を含む（`<env>/<role の ID>:<実行 ID>/manifest.json`）。role を作り直すと role の ID が変わり、以後の plan の manifest は新しい key に置かれる。前の key の manifest は保持の期間のあいだ残り、apply は起動に渡した key と版 ID で、照合は起動に渡した key の唯一の版で読む。どちらも、manifest に記録した plan の session の AssumedRoleId と実行 ID から key を組み直して、渡した key と照らすので、作り直しは過去の記録の読みを壊さない（[ops-ledger/ADR-0102](docs/adr/0102-ledger-bucket-policy.md) 決定3）

## 検証方法

- Unit Test（`tests/ledger.tftest.hcl`）: Bucket の名前、env からの既定の保持（log-archive は COMPLIANCE の入力の日数、sandbox は GOVERNANCE の1日）と `force_destroy` の導出、記録の鍵とアクセスログの配送の配線、鍵の利用者の分け方（plan の書き手・apply の書き手・読み手を、同じアカウントと別のアカウントで）と、別のアカウントの書き手と読み手のアカウントへの alias 越しの DescribeKey
- Unit Test（`internal/ledger-bucket/tests/`）: Bucket の namespace と Object Lock、版、公開の遮断、SSE-KMS（Bucket Key を使わない）、lifecycle の日数、アクセスログの配送、Bucket Policy の文の完全一致、同じアカウントの読み手の受け入れと書き手を兼ねる読み手の拒否、module の入力の検査
- Contract Test（`tests/validation.tftest.hcl`）: 入力の受ける形と拒む形
- reference（`reference/`）: plan と、Policy Test の入力
- Policy Test（`make tf-policy`）: reference の plan で、鍵の別のアカウントの書き手と読み手の文が、宣言の Key Policy の、決まった形の文に限られること（`PLAN-KMS-03`）、同じアカウントの読み手の接頭辞の文（`PLAN-KMS-12`）、alias 越しの DescribeKey の文（`PLAN-KMS-13`）。log-archive の workload root の mock の plan で、既定の保持が COMPLIANCE の日数で、`If-None-Match` の無い書き込みと削除を拒み、plan の書き手の Allow が自分の session の manifest だけであること（`plan.env_ops_ledger` の `PLAN-OPL-*`。ADR-0606 決定16）

## 保証しないもの

- 書き手の IAM policy が、Key Policy と Bucket Policy の許可と一致すること（書き手の role を持つ `deployment-identity` が見る）
- 実際の AWS で、`If-None-Match` の無い書き込みと、削除が拒まれること（実環境テストは別の変更で足す）
- Bucket・鍵・配送の設定の統制が届かない範囲（管理アカウントの主体、SCP の拡張より前の間など）。[ops-ledger/ADR-0105](docs/adr/0105-ledger-config-changed-only-by-ci-apply.md) の保証しないこと
- 実際の要求で、`:` を含む key への書き込みが通ることと、別のアカウントの plan の role の要求で Bucket Policy の `${aws:userid}` が置き換わること。plan の書き手（各 env の ci-ops-plan の role）は GitHub の OIDC でしか引き受けられないので、所有者の手元の入口では確かめられない。最初の sandbox の ops-plan の起動で確かめ、それまで ops-plan の workflow を有効にしない（[ops-ledger 手順書](../../docs/setup/ops-ledger.md)）

## 公式実装の参照（[ADR-0206](../../docs/adr/0206-official-implementations-as-reference.md) 決定7・8）

参照日: 2026-12-15（`aws:userid` と SSE-KMS の PutObject の権限は 2026-12-16）

AWS Provider v6.73.0

- 参照した一次資料: Amazon S3 User Guide の [Locking objects with Object Lock](https://docs.aws.amazon.com/AmazonS3/latest/userguide/object-lock.html)・[Prevent object overwrites with conditional writes](https://docs.aws.amazon.com/AmazonS3/latest/userguide/conditional-writes.html)・[Enforce conditional writes](https://docs.aws.amazon.com/AmazonS3/latest/userguide/conditional-writes-enforce.html)・[Logging options for Amazon S3](https://docs.aws.amazon.com/AmazonS3/latest/userguide/logging-with-S3.html)・[Security best practices](https://docs.aws.amazon.com/AmazonS3/latest/userguide/security-best-practices.html)、Security Hub の [S3 のコントロール](https://docs.aws.amazon.com/securityhub/latest/userguide/s3-controls.html)、AWS KMS の [PutKeyPolicy](https://docs.aws.amazon.com/kms/latest/APIReference/API_PutKeyPolicy.html)、Amazon S3 User Guide の [Using server-side encryption with AWS KMS keys (SSE-KMS)](https://docs.aws.amazon.com/AmazonS3/latest/userguide/UsingKMSEncryption.html)、IAM User Guide の [IAM policy elements: Variables and tags](https://docs.aws.amazon.com/IAM/latest/UserGuide/reference_policies_variables.html)

採用した知見:

- COMPLIANCE の既定の保持（Security Hub S3.15）。版管理（Object Lock の前提、S3.14）
- customer managed key による SSE-KMS（S3.17）
- 条件付きの書き込みを Bucket Policy の `s3:if-none-match` で強制すること（S3 User Guide「Enforce conditional writes」）
- Bucket Policy の TLS の要求（S3.5）、Public Access Block と ACL の無効化
- lifecycle（S3.10・S3.13）。非現在の版と失効した delete marker を消し、現在の版は失効させない（[ops-ledger/ADR-0101](docs/adr/0101-object-lock-retention.md)）
- Key Policy の主体は在って見えなければならない（PutKeyPolicy）。書き手の role を名指すのは、その role が在った後にする
- 単一の SSE-KMS の PutObject は `kms:GenerateDataKey` だけを要し、multipart は `kms:Decrypt` も要る（S3 User Guide「Using server-side encryption with AWS KMS keys」）
- assumed-role の session の `aws:userid` は `<role の ID>:<session の名前>` で、resource policy の Resource の ARN の resource の部分に policy 変数を置ける（IAM User Guide「IAM policy elements: Variables and tags」）。plan の書き手の manifest の key をこれで限る

採用しなかった知見と理由:

- リージョン間の複製（S3.7）、MFA delete（S3.20）、event notification（S3.11）: [ops-ledger/ADR-0104](docs/adr/0104-deviations-replication-mfa-delete-notifications.md)
- S3 宛てのサーバーアクセスログ（S3.9）: [ops-ledger/ADR-0103](docs/adr/0103-server-access-logs-to-cloudwatch.md)
- Bucket Key: KMS の CloudTrail に object ごとの記録が残らなくなる（[ops-ledger/ADR-0201](docs/adr/0201-ledger-key.md)）
- object と bucket の操作の記録に CloudTrail の data event を使うこと（S3 User Guide の推奨）: 費用がかかり、ADR-0606 は記録の Put の照合を対象外にしている

## 公式推奨からの逸脱（[ADR-0207](../../docs/adr/0207-default-value-policy.md) 決定11）

| 逸脱 | 記録 |
| --- | --- |
| S3 宛てのサーバーアクセスログを持たない（S3.9） | [ops-ledger/ADR-0103](docs/adr/0103-server-access-logs-to-cloudwatch.md) |
| リージョン間の複製・MFA delete・event notification を持たない（S3.7・S3.20・S3.11） | [ops-ledger/ADR-0104](docs/adr/0104-deviations-replication-mfa-delete-notifications.md) |
