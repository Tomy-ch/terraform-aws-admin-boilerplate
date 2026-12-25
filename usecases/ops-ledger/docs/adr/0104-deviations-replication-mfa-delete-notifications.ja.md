> このファイルは `0104-deviations-replication-mfa-delete-notifications.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# ADR-0104: 記録の Bucket に、リージョン間の複製・MFA delete・event notification を持たせない

- Status: Accepted
- Date: 2026-12-15
- Scope: ops-ledger
- Related: repository-wide/ADR-0207 (default-value-policy), repository-wide/ADR-0501 (development-tooling-composition), audit-evidence/ADR-0103 (deviations-replication-mfa-delete-notifications)

## Context

公式推奨のうち、次の3つをこのユースケースは採らない。

- Security Hub の S3.7（リージョン間の複製）
- Security Hub の S3.20（MFA delete）
- Security Hub の S3.11（event notification）

audit-evidence は、保管庫について同じ3つを採らないと記録している（audit-evidence/ADR-0103 (deviations-replication-mfa-delete-notifications)）。

## Decision

1. リージョン間の複製を持たない（repository-wide/ADR-0207 (default-value-policy) 決定11 の記録）。
   - 理由: 記録は ops-migrate の操作の監査の証跡で、ops-migrate は AWS の側の CloudTrail と照合する。リージョンの障害で記録が読めない間は、照合を止めて待てばよい。複製先にも Object Lock と鍵と Bucket Policy が要り、記録先が2つになる
   - 影響: リージョンの障害の間、記録を書けず、ops-migrate の apply は意図を記録できないので送らない（repository-wide/ADR-0606 (out-of-band-aws-operations) 決定14）
   - 代替案: 別のリージョンへの複製（採らない。上の理由）
   - 見直し条件: 記録の可用性の要件が、ops-migrate を止めることを許さなくなったとき
2. MFA delete を持たない（同 決定11）。
   - 理由: 版の削除は Bucket Policy が全主体に拒み、保持の中の版は COMPLIANCE が守る。MFA delete は root の操作でしか設定できず、Terraform で宣言できない
   - 影響: S3.20 の所見が残る
   - 代替案: root で MFA delete を設定する（採らない。宣言の外の状態になる）
   - 見直し条件: MFA delete を宣言で持てるようになったとき
3. event notification を持たない（同 決定11）。
   - 理由: 記録の書き込みを知らせる先が無い。ops-migrate の結果は、ops-migrate の照合と公開の要約が持つ
   - 影響: S3.11 の所見が残る
   - 代替案: 書き込みを Topic へ通知する（採らない。受ける先が無い）
   - 見直し条件: 記録の書き込みを契機に動かす処理を足すとき
4. 同じ理由で、Checkov の CKV_AWS_144（複製）と CKV2_AWS_62（event notification）を、`internal/ledger-bucket/main.tf` の記録の Bucket に限って抑止する（repository-wide/ADR-0501 (development-tooling-composition) 決定13）。撤回の条件は、この ADR が変わったとき。

## 検討した代替案

決定1〜3 の各項の「代替案」を見よ。

### 評価

| 評価軸 | 複製・MFA delete・通知を持つ | 採用案 |
| --- | --- | --- |
| Security | 中（宣言の外の状態） | 高 |
| Testability | 低 | 高 |
| Contract Clarity | 中 | 高 |
| Maintainability | 低（記録先が2つ） | 高 |
| Scope Control | 低 | 高 |

評価軸の定義は repository-wide/ADR-0101 (architecture-principles) を参照する。

## 意図的に捨てるもの

- リージョンの障害の間の記録
- MFA delete の二重の守り

## 保証範囲

- 保証すること: 機械の検査で保証するものは無い（このユースケースが複製のルールと通知の resource を書かないことは、レビューが見る）
- 保証しないこと: リージョンの障害の間の書き込み。ほかの主体が複製のルールや通知を足さないこと

## 検証方法

- 機械の検査を持たない（このユースケースは複製のルールと通知の resource を書かない。レビューが見る）。ほかの主体がそれらを足すことの拒否は、決定の外（ops-ledger/ADR-0102 (ledger-bucket-policy) 決定6 の統制）
- 抑止が `internal/ledger-bucket/main.tf` の行に限られ、理由と撤回の条件を持つことは、機械の検査を持たない（レビューが見る）

## 影響

- Security Hub の S3.7・S3.11・S3.20 の所見が残る。

## 見直し条件

- 決定1〜3 の各項の見直し条件
