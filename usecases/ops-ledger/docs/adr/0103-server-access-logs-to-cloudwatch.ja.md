> このファイルは `0103-server-access-logs-to-cloudwatch.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# ADR-0103: 記録の Bucket の S3 サーバーアクセスログを、CloudWatch Logs へ配送する

- Status: Accepted
- Date: 2026-12-15
- Scope: ops-ledger
- Related: repository-wide/ADR-0207 (default-value-policy), repository-wide/ADR-0501 (development-tooling-composition), audit-evidence/ADR-0104 (server-access-logs-to-cloudwatch)

## Context

Security Hub の S3.9 は、汎用の Bucket に S3 サーバーアクセスログを求める。ログの送り先の Bucket は、同じ region で、既定の保持（Object Lock）を持たないことが要件である（Security Hub の S3 のコントロール）。S3 User Guide は、Bucket と object の操作の記録に CloudTrail を推し、サーバーアクセスログは認証の失敗の要求も残す、と比べている（「Logging options for Amazon S3」）。audit-evidence は、保管庫のアクセスログを CloudWatch Logs へ配送している（audit-evidence/ADR-0104 (server-access-logs-to-cloudwatch)）。

## Decision

1. 記録の Bucket の S3 サーバーアクセスログを、`modules/vended-log-group` で、同じアカウントの CloudWatch Logs の Log Group へ配送する。手元の経路の記録の Bucket（ops-ledger/ADR-0001 決定1）のサーバーアクセスログも、同じ Log Group と delivery destination へ送る。delivery source は Bucket ごとに1つずつ持ち、受け側の resource policy の `aws:SourceArn` に、その2つだけを並べる。
2. Log Group は専用の鍵で暗号化し、保持の日数を入力 `access_log_retention_days` で受け、log-archive では削除の保護を掛ける。
3. S3 宛てのアクセスログを持たないことを、公式推奨からの逸脱として記録する（repository-wide/ADR-0207 (default-value-policy) 決定11）。
   - 外れる対象: Security Hub S3.9
   - 理由: Object Lock の Bucket は送り先にできず、送り先のために Object Lock の無い Bucket を足すと、その Bucket 自身のログと保持の扱いが要る。audit-evidence と同じ配送にそろえる
   - 影響: S3.9 が、この Bucket を所見として挙げる
   - 代替案: 送り先の S3 の Bucket を足す（採らない。上の理由）
   - 見直し条件: S3.9 が CloudWatch Logs への配送を認めたとき、または S3 宛ての送り先の Bucket を組織で1つ持つことにしたとき
<!-- sonarcloud:replace-begin -->
4. 同じ理由で、Checkov の CKV_AWS_18 と KICS の f861041c を、`internal/ledger-bucket/main.tf` の記録の Bucket に限って抑止する（repository-wide/ADR-0501 (development-tooling-composition) 決定13）。撤回の条件は、それぞれの道具が CloudWatch Logs への配送を認めたとき。SonarCloud の S6258 も、`sonar-project.properties` の `s6258opsledger` で `internal/ledger-bucket/**` に限って抑止する。撤回の条件は、この ADR が変わったとき。
<!-- sonarcloud:replace-with -->
<!-- = 4. 同じ理由で、Checkov の CKV_AWS_18 と KICS の f861041c を、`internal/ledger-bucket/main.tf` の記録の Bucket に限って抑止する（repository-wide/ADR-0501 (development-tooling-composition) 決定13）。撤回の条件は、それぞれの道具が CloudWatch Logs への配送を認めたとき。 -->
<!-- sonarcloud:replace-end -->

## 検討した代替案

### 案A: S3 宛ての送り先の Bucket を足す

抑止は要らないが、送り先の Bucket のログ・保持・鍵を別に決める要がある。audit-evidence と形が割れる。採らない。

### 案B: CloudTrail の data event で記録の Bucket の操作を残す

S3 User Guide の推奨だが、費用がかかり、repository-wide/ADR-0606 (out-of-band-aws-operations) は記録の Put の照合を対象外にした。採らない。

### 評価

| 評価軸 | 案A | 案B | 採用案 |
| --- | --- | --- | --- |
| Security | 中 | 高 | 中 |
| Testability | 中 | 中 | 高 |
| Contract Clarity | 中 | 中 | 高 |
| Maintainability | 低 | 中 | 高（audit-evidence と同じ形） |
| Scope Control | 低 | 中 | 高 |

評価軸の定義は repository-wide/ADR-0101 (architecture-principles) を参照する。

## 意図的に捨てるもの

- S3 宛てのサーバーアクセスログ（Security Hub S3.9 の合格）

## 保証範囲

- 保証すること: 記録の Bucket のアクセスログが、Log Group へ配送される設定であること
- 保証しないこと: 配送が実際に届くこと

## 検証方法

- Unit Test（`internal/ledger-bucket/tests/bucket.tftest.hcl`）: delivery source の log type と、配送の元と宛先
- Unit Test（`tests/ledger.tftest.hcl`）: Log Group の名前と、記録の Bucket の配送の宛先がその Log Group の delivery destination であること。2つの Bucket の ARN から別々の source と delivery が同じ destination へ向き、受け側の `aws:SourceArn` がその2つだけであること
- Security: SonarCloud の S6258 の抑止は `sonar-project.properties` の `s6258opsledger` が持つ <!-- sonarcloud:line -->
<!-- sonarcloud:replace-begin -->
- Checkov と KICS の抑止が `internal/ledger-bucket/main.tf` の行に、SonarCloud の抑止が `internal/ledger-bucket/**` に限られ、理由と撤回の条件を持つことは、機械の検査を持たない（レビューが見る）
<!-- sonarcloud:replace-with -->
<!-- = - Checkov と KICS の抑止が `internal/ledger-bucket/main.tf` の行に限られ、理由と撤回の条件を持つことは、機械の検査を持たない（レビューが見る） -->
<!-- sonarcloud:replace-end -->

## 影響

- Security Hub の S3.9 の所見が2件残る（CI の経路と手元の経路の記録の Bucket）。

## 見直し条件

- 決定3 の見直し条件
