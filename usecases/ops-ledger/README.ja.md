> このファイルは `README.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# ops-ledger

Terraform の外の AWS の書き込み（[ADR-0606](../../docs/adr/0606-out-of-band-aws-operations.md)）の行ごとの記録を、書き換えと削除のできない形で保管するユースケース。ログ保管（log-archive）のアカウントに、Object Lock を掛けた S3 Bucket と記録を暗号化する鍵を、経路ごとに1組ずつ（CI の経路と、`local_writers` を渡したときの手元の経路）持ち、2つの Bucket の S3 サーバーアクセスログの受け口を1つ持つ（[ops-ledger/ADR-0001](docs/adr/0001-log-archive-placement.md)）。

## 解決する問題

ops-migrate の承認・試行・行の意図と結果を、保持の期間のあいだ、Bucket Policy と Object Lock が消すことも書き直すことも拒む場所に残す（ADR-0606 決定14・16）。書き手は各 env の ops-migrate の role で、apply の role は自分の env の key の接頭辞（`<env>/`）の下に、plan の role は自分の session の manifest（`<env>/<role の ID>:<実行 ID>/manifest.json`。Bucket Policy の Allow の Resource の `${aws:userid}` で限る）だけに、条件付きの書き込み（`If-None-Match`）で書ける（[ops-ledger/ADR-0102](docs/adr/0102-ledger-bucket-policy.md)）。apply の role は、書く前に承認した manifest と試行の記録を版 ID で読むので、自分の env の記録の一覧と読み取りと復号も持つ。暗号化の header を省くか、記録の鍵を名指した SSE-KMS だけを受ける。記録は小さい（1件が数 KB）前提で、書き手は単一の PutObject で書く。plan の書き手の鍵の許可はデータ鍵の生成だけなので、multipart の書き込みはできない。単一の PutObject はデータ鍵の生成だけを要する（[ops-ledger/ADR-0201](docs/adr/0201-ledger-key.md)）。Bucket・鍵・配送の設定は、SCP が log-archive の CI の apply の role の外から変えさせない（[ops-ledger/ADR-0105](docs/adr/0105-ledger-config-changed-only-by-ci-apply.md)）。

## 実行形態とネットワーク境界

- AWS の上で動く処理は無い。書き手は、各アカウントの CI の ops-migrate の role（CI の記録の Bucket）と、`local_writers` に渡した break-glass の手元の実行（手元の経路の記録の Bucket）で、どちらも ADR-0606 の経路だけが書く。CI の role は手元の経路の記録の Bucket に書けずその鍵を使えず、break-glass の role は CI の記録の Bucket に書けずその鍵を使えない（ADR-0606 決定19）
- 外への egress は無い。Bucket は Public Access Block の4項目をすべて有効にし、ACL を無効にする（`BucketOwnerEnforced`）
- TLS でない要求と、`If-None-Match` の無い書き込みは、Bucket Policy の Deny で拒否する
- サーバーアクセスログは CloudWatch Logs の配送で同じアカウントの Log Group へ送る（[ops-ledger/ADR-0103](docs/adr/0103-server-access-logs-to-cloudwatch.md)）

## 公開契約

| 入力 | 型 | 意味 |
| --- | --- | --- |
| `project` | `string`（英小文字と数字） | 名前の先頭に置くプロジェクトの token。クラウドの種類の名前（`modules/project-token` の `cloud_words`）を部分にも含まない（[ADR-0210](../../docs/adr/0210-project-token-names-role-not-cloud.md)） |
| `env` | `log-archive` | 置くアカウントの env の token。保持を COMPLIANCE で掛ける（[ops-ledger/ADR-0101](docs/adr/0101-object-lock-retention.md)） |
| `retention_days` | `number`（365 以上 3653 以下の整数、既定値なし） | 記録の各版をロックする日数。誰も短縮できない。lifecycle は現在の版を失効させない（非現在の版は、保持の後に lifecycle が消す） |
| `access_log_retention_days` | `number`（365, 400, 545, 731, 1096, 1827, 2192, 2557, 2922, 3288, 3653） | サーバーアクセスログの Log Group の保持日数 |
| `writers` | `map(object({ plan = optional(set(string), []), apply = optional(set(string), []) }))`（key は env の名前で、英小文字で始まる英小文字・数字・ハイフン。値は IAM role の ARN（path を持ってよい）。1つ以上の env と、各 env に合わせて1つ以上の role。1つの role は1か所だけ。既定値なし） | 記録を書く role。`plan` の role は、その env の自分の session の manifest（`<env>/${aws:userid}/manifest.json`。`aws:userid` は `<role の ID>:<実行 ID>`）だけに、`apply` の role（CI の apply の role）は、その env の key の接頭辞 `<env>/` の下に書け、同じ接頭辞の下の版を一覧し（`s3:ListBucketVersions`）、版 ID を添えて読み（`s3:GetObjectVersion`）、復号できる（[ops-ledger/ADR-0102](docs/adr/0102-ledger-bucket-policy.md)・[0201](docs/adr/0201-ledger-key.md)） |
| `readers` | `map(set(string))`（key は env の名前で、英小文字で始まる英小文字・数字・ハイフン。値は IAM role の ARN（path を持ってよい）。各 env に1つ以上の role。既定は空。書き手と兼ねない） | 記録を読む role。各 role は、その env の key の接頭辞の下だけを、版の一覧と版 ID を添えた読み取りで読める（版を名指さない `s3:GetObject` と `s3:ListBucket` は許さない）。記録の Bucket と同じアカウントの role も受ける（[ops-ledger/ADR-0201](docs/adr/0201-ledger-key.md)） |
| `local_writers` | `map(set(string))`（key は env の名前で、英小文字で始まる英小文字・数字・ハイフン。値は IAM role の ARN（path を持ってよい）。各 env に1つ以上の role。1つの role は1か所だけで、`writers`・`readers` と兼ねない。既定は空） | 手元の経路（ADR-0606 決定19）の記録を書く role（各 env の break-glass の role）。空でなければ、CI の記録と別の Bucket（`<project>-<env>-ops-local-<account>-<region>-an`）と鍵（alias `<project>-<env>-ops-local`）を作り、各 role に、`writers` の `apply` と同じ形（その Bucket の `<env>/` の下への条件付きの書き込みと、版の一覧と版 ID を添えた読み取りと、その鍵の S3 を経たデータ鍵の生成と復号）だけを許す。別のアカウントの root への `kms:DescribeKey` は許さない。空なら、手元の経路の Bucket と鍵を作らない（[ops-ledger/ADR-0102](docs/adr/0102-ledger-bucket-policy.md) 決定7・[0201](docs/adr/0201-ledger-key.md) 決定2） |

| 出力 | 意味 |
| --- | --- |
| `bucket_name` | 記録の Bucket の名前（`<project>-<env>-ops-ledger-<account>-<region>-an`）。Bucket Policy の後に決まる |
| `bucket_arn` | 記録の Bucket の ARN |
| `kms_key_arn` | 記録の鍵の ARN。別のアカウントの書き手と読み手の IAM policy にも、Key Policy と同じ許可が要る（[ops-ledger/ADR-0201](docs/adr/0201-ledger-key.md)） |
| `local_bucket_name` | 手元の経路の記録の Bucket の名前（`<project>-<env>-ops-local-<account>-<region>-an`）。Bucket Policy の後に決まる。`local_writers` が空なら `null` |
| `local_bucket_arn` | 手元の経路の記録の Bucket の ARN。`local_writers` が空なら `null` |
| `local_kms_key_arn` | 手元の経路の記録の鍵の ARN。手元の経路は Bucket と一組で受ける。`local_writers` が空なら `null` |

## supported / unsupported

supported:

- ops-migrate の行ごとの記録の保管（env ごとの key の接頭辞。CI の経路と手元の経路で別の Bucket と鍵）
- log-archive での COMPLIANCE の保持
- Bucket の S3 サーバーアクセスログの CloudWatch Logs への配送

unsupported:

| 要求 | 理由 |
| --- | --- |
| log-archive 以外のアカウントに置く、経路ごとの1つの外に Bucket を置く | [ops-ledger/ADR-0001](docs/adr/0001-log-archive-placement.md) |
| ops-migrate のほかの書き手（AWS のサービス、人の直接の書き込み） | [ops-ledger/ADR-0102](docs/adr/0102-ledger-bucket-policy.md) |
| 書き手が object ごとに既定と違う mode か既定と違う日数の保持を指定すること、legal hold | Bucket Policy が拒む（同上） |
| リージョン間の複製、MFA delete、event notification | [ops-ledger/ADR-0104](docs/adr/0104-deviations-replication-mfa-delete-notifications.md) |
| storage class の移行 | 記録は小さく、費用の最適化の一意の推奨が無い |
| 記録の Put の、CloudTrail の data event による照合 | ADR-0606 の決定17 の対象外 |

## 所有者

| resource | 所有 |
| --- | --- |
| 記録の Bucket と attachment、Bucket Policy、lifecycle、delivery source と delivery、入力の precondition | [`internal/ledger-bucket`](internal/ledger-bucket/)（Object Lock は `modules/s3` に無いので、Bucket ごとここに置く）。CI の経路と手元の経路で2回呼ぶ |
| 2つの記録の鍵、アクセスログの鍵 | [`modules/kms`](../../modules/kms/README.md) を3回呼ぶ |
| アクセスログの Log Group、resource policy、delivery destination（2つの Bucket で共有する） | [`modules/vended-log-group`](../../modules/vended-log-group/README.md) |
| 書き手と読み手の role と、その IAM policy | このユースケースの外（`deployment-identity`。ADR-0606 決定12） |

## 依存するユースケースと判断 Issue

- 書き手と読み手: ops-migrate の role（#1909、`deployment-identity`）。role の ARN を `writers`・`readers` に渡す。手元の経路の書き手は各 env の break-glass の role（`organization-baseline`）で、`local_writers` に渡す。Key Policy は主体が在って見えることを求めるので、role を作った後に呼ぶ
- アカウント: log-archive のアカウント。log-archive の workload root（`env/log-archive/`）が呼ぶ。apply の順（identity root の段1、このユースケース、段2 の鍵の文）は [ops-ledger 手順書](../../docs/setup/ops-ledger.md)
- 統制: `organization-baseline` の SCP `protect-log-vault`。CI の apply の role だけを例外にする。手元の経路の記録の構成物を作ってから SCP がそれを名指すまでの間は保護の外にある（[ops-ledger/ADR-0105](docs/adr/0105-ledger-config-changed-only-by-ci-apply.md)）

## 運用

- plan の書き手の manifest の key は、plan の role の ID を含む（`<env>/<role の ID>:<実行 ID>/manifest.json`）。role を作り直すと role の ID が変わり、以後の plan の manifest は新しい key に置かれる。前の key の manifest は保持の期間のあいだ残り、apply は起動に渡した key と版 ID で、照合は起動に渡した key の唯一の版で読む。どちらも、manifest に記録した plan の session の AssumedRoleId と実行 ID から key を組み直して、渡した key と照らすので、作り直しは過去の記録の読みを壊さない（[ops-ledger/ADR-0102](docs/adr/0102-ledger-bucket-policy.md) 決定3）

## 検証方法

- Unit Test（`tests/ledger.tftest.hcl`）: Bucket の名前、既定の保持（COMPLIANCE の入力の日数）と `force_destroy` を持たないこと、記録の鍵とアクセスログの配送の配線、鍵の利用者の分け方（plan の書き手・apply の書き手・読み手を、同じアカウントと別のアカウントで）と、別のアカウントの書き手と読み手のアカウントへの alias 越しの DescribeKey。手元の経路の記録の Bucket と鍵の配線（Allow と鍵の利用者が `local_writers` の role だけで、CI の記録の Bucket と鍵が break-glass の role を名指さないこと）、2つの Bucket のアクセスログが別々の delivery source から同じ delivery destination へ向くこと、`local_writers` が空なら作らないこと、6つの env での両方の Bucket Policy と Key Policy の長さ
- Unit Test（`internal/ledger-bucket/tests/`）: Bucket の namespace と Object Lock、版、公開の遮断、SSE-KMS（Bucket Key を使わない）、lifecycle の日数、アクセスログの配送、Bucket Policy の文の完全一致、同じアカウントの読み手の受け入れと書き手を兼ねる読み手の拒否、module の入力の検査
- Contract Test（`tests/validation.tftest.hcl`）: 入力の受ける形と拒む形。経路をまたぐ role の重なりの拒否は、両方の Bucket の module の precondition（`internal/ledger-bucket/tests/policy.tftest.hcl`）と、親がその module へ相手の経路の role を渡すこと（`tests/ledger.tftest.hcl`）が見る
- reference（`reference/`）: plan と、Policy Test の入力
- Policy Test（`make tf-policy`）: reference の plan で、鍵の別のアカウントの書き手と読み手の文が、宣言の Key Policy の、決まった形の文に限られること（`PLAN-KMS-03`）、同じアカウントの読み手の接頭辞の文（`PLAN-KMS-12`）、alias 越しの DescribeKey の文（`PLAN-KMS-13`）。log-archive の workload root の mock の plan で、既定の保持が COMPLIANCE の日数で、`If-None-Match` の無い書き込みと削除を拒み、plan の書き手の Allow が自分の session の manifest だけであること。手元の経路の記録の Bucket と鍵にも同じ規則を当て、Allow と鍵の暗号操作が break-glass の role だけであること（`plan.env_ops_ledger` の `PLAN-OPL-*`。ADR-0606 決定16・19）
- 実環境テスト（Integration / E2E）: 持たない（[ADR-0401](../../docs/adr/0401-testing-policy.md)）。mock で検出できない故障モードは「保証しないもの」が持つ

## 保証しないもの

- 書き手の IAM policy が、Key Policy と Bucket Policy の許可と一致すること（書き手の role を持つ `deployment-identity` が見る）
- 次は、実際の AWS で確かめるテストを持たない。文の形は Unit の Bucket Policy の完全一致が見る
  - Object Lock の Bucket の作成が account regional namespace で通ること
  - Object Lock の既定の保持と既定の暗号化（記録の鍵、Bucket Key なし）が、実際の Bucket の設定として読めること
  - TLS でない要求が拒まれること
  - `If-None-Match` の無い書き込みが拒まれ、条件付きの書き込みが既に在る key で 412 になること
  - 暗号化の header を省いた書き込みが、Bucket の既定の暗号化で記録の鍵を使い、既定の保持が掛かること、`kms:Decrypt` を持たない書き手の単一の `PutObject` が通ること
  - 書き手の env の接頭辞の外の key・記録の鍵でない暗号化（AES256、鍵を省いた `aws:kms`、アクセスログの鍵）の書き込みが拒まれること
  - 保持と legal hold の変更、版の削除、既定と違う mode か日数の保持か legal hold を指定する書き込みが拒まれること
  - 書き手でない主体の書き込み、plan の書き手の manifest の外の書き込み、複製の書き込みが拒まれること
  - 別のアカウントの書き手と読み手が、Bucket Policy と Key Policy で書け、読めること
  - サーバーアクセスログが Log Group に届くこと
  - lifecycle の失効が Bucket Policy の Deny に当たらず、保持の後に非現在の版と delete marker が消えること
- 既定と1日に満たない差の保持を指定する書き込みが拒まれること。残りの日数の数え方は公式に記載が無い
- 既定と同じ mode と日数の保持を明示する書き込みが通ること。記録の書き手は保持を指定しない
- 保持の期限を指定する書き込みが残りの日数の条件キーを持つこと。持たなければ短い保持と長い保持の拒否は効かない。保持を指定する put-object が `s3:PutObjectRetention` の認可も受けるかは公式に記載が無い
- 版 ID を指定した削除の拒否に、`s3:DeleteObjectVersion` のほかに `s3:DeleteObject` の Deny も要るか（[ops-ledger/ADR-0101](docs/adr/0101-object-lock-retention.md) 決定5）。Bucket Policy が両方を拒む
- Bucket・鍵・配送の設定の統制が届かない範囲（管理アカウントの主体、`sts:AssumeRoot` の root のセッションなど）。[ops-ledger/ADR-0105](docs/adr/0105-ledger-config-changed-only-by-ci-apply.md) の保証しないこと
- 実際の要求で、`:` を含む key への書き込みが通ることと、別のアカウントの plan の role の要求で Bucket Policy の `${aws:userid}` が置き換わること。plan の書き手（各 env の ci-ops-plan の role）は GitHub の OIDC でしか引き受けられないので、所有者の手元の入口では確かめられない。最初の dev の ops-plan の起動で確かめ、それまで ops-plan の workflow を有効にしない（[ops-ledger 手順書](../../docs/setup/ops-ledger.md)）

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
