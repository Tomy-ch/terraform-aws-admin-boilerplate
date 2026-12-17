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
| 書き手が object ごとに既定と違う mode か既定と違う日数の保持を指定すること、legal hold | Bucket Policy が拒む（同上） |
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
- アカウント: log-archive のアカウント。log-archive の workload root（`env/log-archive/`）が呼ぶ。apply の順（identity root の段1、このユースケース、段2 の鍵の文）は [ops-ledger 手順書](../../docs/setup/ops-ledger.md)
- 統制: `organization-baseline` の SCP `protect-log-vault`。CI の apply の role だけを例外にする（[ops-ledger/ADR-0105](docs/adr/0105-ledger-config-changed-only-by-ci-apply.md)）

## 運用

- plan の書き手の manifest の key は、plan の role の ID を含む（`<env>/<role の ID>:<実行 ID>/manifest.json`）。role を作り直すと role の ID が変わり、以後の plan の manifest は新しい key に置かれる。前の key の manifest は保持の期間のあいだ残り、apply は起動に渡した key と版 ID で、照合は起動に渡した key の唯一の版で読む。どちらも、manifest に記録した plan の session の AssumedRoleId と実行 ID から key を組み直して、渡した key と照らすので、作り直しは過去の記録の読みを壊さない（[ops-ledger/ADR-0102](docs/adr/0102-ledger-bucket-policy.md) 決定3）

## 検証方法

- Unit Test（`tests/ledger.tftest.hcl`）: Bucket の名前、env からの既定の保持（log-archive は COMPLIANCE の入力の日数、sandbox は GOVERNANCE の1日）と `force_destroy` の導出、記録の鍵とアクセスログの配送の配線、鍵の利用者の分け方（plan の書き手・apply の書き手・読み手を、同じアカウントと別のアカウントで）と、別のアカウントの書き手と読み手のアカウントへの alias 越しの DescribeKey
- Unit Test（`internal/ledger-bucket/tests/`）: Bucket の namespace と Object Lock、版、公開の遮断、SSE-KMS（Bucket Key を使わない）、lifecycle の日数、アクセスログの配送、Bucket Policy の文の完全一致、同じアカウントの読み手の受け入れと書き手を兼ねる読み手の拒否、module の入力の検査
- Contract Test（`tests/validation.tftest.hcl`）: 入力の受ける形と拒む形
- reference（`reference/`）: plan と、Policy Test の入力
- Policy Test（`make tf-policy`）: reference の plan で、鍵の別のアカウントの書き手と読み手の文が、宣言の Key Policy の、決まった形の文に限られること（`PLAN-KMS-03`）、同じアカウントの読み手の接頭辞の文（`PLAN-KMS-12`）、alias 越しの DescribeKey の文（`PLAN-KMS-13`）。log-archive の workload root の mock の plan で、既定の保持が COMPLIANCE の日数で、`If-None-Match` の無い書き込みと削除を拒み、plan の書き手の Allow が自分の session の manifest だけであること（`plan.env_ops_ledger` の `PLAN-OPL-*`。ADR-0606 決定16）
- Integration（sandbox）（`make ci-test-sandbox-ops-ledger`。workflow `terraform-test-sandbox.yaml` が、宣言か依存の変わった push と手動の起動で走らせる）: 下の故障モードのうち、複製が見ると書いたもの

複製のテストは、[ADR-0401](../../docs/adr/0401-testing-policy.md) 決定14 の既定（実行ごとに作成して破棄する）の形である。検証の fixture `tests/integration/replica/` を検証の driver（`scripts/replica-test`）が apply し、ops-ledger の検証の中身（`scripts/replica-probe-ops-ledger`）が確かめ、検証の driver が destroy し、残りを期待残存（`scripts/replica-test/expected/ops-ledger.json`）と照らす。複製は別の `project`（接頭辞 `itol`）で env `sandbox` として作り、常駐の構成物と名前・鍵を共有しない。書き手は検証の role だけで、env `sandbox` の apply に置く（plan の書き手と読み手は置かない。同じアカウントの読み手は、このユースケースの precondition が拒む）。検証の role は、記録の鍵の `kms:Decrypt` を IAM でも Key Policy でも持たない。複製を作り消す権限は、検証の role（[deployment-identity/ADR-0201](../deployment-identity/docs/adr/0201-enumerated-permissions.md) 決定23）が持つ。破棄の後の期待残存は2つの鍵（識別子 = 鍵の ARN、状態 `PendingDeletion`、期限 = 削除の予定日が30日後）。fixture の output と宣言の名前の結び付きは、fixture の `tests/plan.tftest.hcl` が mock で見る。

mock では検出できない故障モードと、それを見るもの:

- Object Lock の Bucket の作成が account regional namespace で通ること —— 複製の apply（Integration）
- Object Lock の既定の保持と既定の暗号化（記録の鍵、Bucket Key なし）が、実際の Bucket の設定として読めること —— 複製の `settings` が、GOVERNANCE・1日と、ルール1つの記録の鍵の SSE-KMS で Bucket Key を使わないことを読む（Integration）。COMPLIANCE は見ない
- TLS でない要求が拒まれること —— 複製の `settings` が、http の endpoint への list-objects-v2 が resource-based policy の明示の Deny で拒まれることを見る（対照は https の同じ要求）
- `If-None-Match` の無い書き込みが拒まれ、条件付きの書き込みが既に在る key で 412 になること —— 複製の `write` が、条件の無い put の拒否と、同じ key への2回目の条件付きの put の `PreconditionFailed` を見る（Integration）
- 暗号化の header を省いた書き込みが、Bucket の既定の暗号化で記録の鍵を使い、既定の保持が掛かること、`kms:Decrypt` を持たない書き手の単一の `PutObject` が通ること —— 複製の `write` が、検証の role（同じアカウントの書き手）の条件付きの put が通り、版が記録の鍵の SSE-KMS（Bucket Key なし）で、GOVERNANCE・書いた時刻から1日で保持されることを見る（Integration）。別のアカウントの書き手と、multipart の書き込みは見ない
- 書き手の env の接頭辞の外の key・記録の鍵でない暗号化（AES256、鍵を省いた `aws:kms`、アクセスログの鍵）の書き込みが拒まれること —— 複製の `write` が、resource-based policy の明示の Deny で拒まれることを見る（対照は、記録の鍵を名指す条件付きの put）
- 保持と legal hold の変更、版の削除、既定と違う日数の保持か legal hold を指定する書き込みが拒まれること —— 複製の `lock` が、書いた版への legal hold を OFF にする要求・保持の延長・版を指定しない削除・版の削除・bypass を付けた版の削除・既定より短い保持と長い保持を指定する put・legal hold（OFF）を指定する put・同じ期限の COMPLIANCE が、resource-based policy の明示の Deny で拒まれることを、通ってしまっても破棄を妨げない順に見る（Integration）。どの文が効いたかは見ない（文の Action と条件は Unit が持つ）
- sandbox で `force_destroy` が GOVERNANCE の版を消せること（Bucket Policy が先に消え、destroy する主体が `s3:BypassGovernanceRetention` を要る） —— 複製の destroy が、書いた版を残した Bucket を消せること（Integration）
- 書き手でない主体の書き込み、plan の書き手の manifest の外の書き込み、複製の書き込みが拒まれること —— 見ない。複製は書き手でない主体と plan の書き手を持たず、複製のルールを置かない。文の形は Unit の Bucket Policy の完全一致が見る
- 別のアカウントの書き手と読み手が、Bucket Policy と Key Policy で書け、読めること —— 見ない。複製は1つのアカウントに置く
- サーバーアクセスログが Log Group に届くこと —— 複製は、Log Group・配送元・配送先・配送の作成が通ることだけを見る（Integration）。届くことは、どこも見ない
- lifecycle の失効が Bucket Policy の Deny に当たらず、保持の後に非現在の版と delete marker が消えること —— 見ない。保持と失効に日数が掛かり、実行ごとに作って消す複製と両立しない

## 保証しないもの

- 書き手の IAM policy が、Key Policy と Bucket Policy の許可と一致すること（書き手の role を持つ `deployment-identity` が見る）
- sandbox の複製のテストが、書き手でない主体の書き込みの拒否、plan の書き手の manifest への限定、複製の書き込みの拒否、別のアカウントの書き手と読み手、サーバーアクセスログの到達、COMPLIANCE の保持、lifecycle の失効を確かめること。複製は検証の role だけを書き手に置く1つのアカウントの構成で、sandbox の保持は GOVERNANCE・1日である
- 既定と違う mode の保持を指定する書き込みが、実際の AWS で拒まれること。複製の既定は GOVERNANCE で、違う mode は COMPLIANCE になり、通れば消せない版を作るので送らない。文の形は Unit の Bucket Policy の完全一致が見る
- 既定と1日に満たない差の保持を指定する書き込みが拒まれること。残りの日数の数え方は公式に記載が無い
- 既定と同じ mode と日数の保持を明示する書き込みが通ること。記録の書き手は保持を指定しない
- 保持の期限を指定する書き込みが残りの日数の条件キーを持つこと。持たなければ短い保持と長い保持の拒否は効かない。保持を指定する put-object が `s3:PutObjectRetention` の認可も受けるかは公式に記載が無く、複製の短い保持と長い保持の書き込みの拒否は保持の変更の拒否でも起きうるので、キーを持つことを示さない
- 版 ID を指定した削除の拒否に、`s3:DeleteObjectVersion` のほかに `s3:DeleteObject` の Deny も要るか（[ops-ledger/ADR-0101](docs/adr/0101-object-lock-retention.md) 決定5）。Bucket Policy が両方を拒むので、複製の拒否の確かめはどちらの文が効いたかを区別できない
- 複製のテストの、COMPLIANCE への変更の拒否の確かめが、通ってしまったときに何も残さないこと。Bucket Policy がその拒否を欠いていると、確かめの要求が書いた版を COMPLIANCE（期限は、その版のいまの期限のまま）に変え、その run の destroy が落ちる。確かめは、ほかの8つの拒否が効いているときだけ、最後に送る
- 複製のテストが落ちた後の片付け。打ち切りや destroy の失敗で残った複製は、掃除の job が消さない。次の run の残存の照合が余剰として赤にし、人が消す
- 複製のテストの、配送（delivery）そのものと Log Group の resource policy の残りの照合。期待残存の照合は、Bucket・鍵・alias・配送元・配送先・Log Group を数え、配送と resource policy を数えない
- Bucket・鍵・配送の設定の統制が届かない範囲（管理アカウントの主体、`sts:AssumeRoot` の root のセッションなど）。[ops-ledger/ADR-0105](docs/adr/0105-ledger-config-changed-only-by-ci-apply.md) の保証しないこと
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
