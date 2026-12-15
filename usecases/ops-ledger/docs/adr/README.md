# Architecture Decision Records (ops-ledger)

`ops-ledger` ユースケースにだけ適用される設計判断。repository-wide の ADR は [`docs/adr/`](../../../../docs/adr/README.md) が持ち、配置と番号は [ADR-0001](../../../../docs/adr/0001-adr-process-and-placement.md) に従う。

## 一覧

### 00 配置

| ID | タイトル | Status |
| --- | --- | --- |
| [0001](0001-log-archive-placement.md) | 記録の Bucket を log-archive のアカウントに1つ置き、sandbox にはこのユースケースの検証のためだけに置く | Accepted |

### 01 保管の保護

| ID | タイトル | Status |
| --- | --- | --- |
| [0101](0101-object-lock-retention.md) | 記録の各版を Object Lock の既定の保持でロックし、同じ日数で失効させる | Accepted |
| [0102](0102-ledger-bucket-policy.md) | Bucket Policy は、主体の例外を持たない Deny と、env ごとの書き手と読み手への Allow だけを持つ | Accepted |
| [0103](0103-server-access-logs-to-cloudwatch.md) | 記録の Bucket の S3 サーバーアクセスログを、CloudWatch Logs へ配送する | Accepted |
| [0104](0104-deviations-replication-mfa-delete-notifications.md) | 記録の Bucket に、リージョン間の複製・MFA delete・event notification を持たせない | Accepted |

### 02 鍵

| ID | タイトル | Status |
| --- | --- | --- |
| [0201](0201-ledger-key.md) | 記録の鍵をこのユースケースが持ち、同じアカウントの書き手に読み書きを、別のアカウントの書き手に暗号化だけを、読み手に復号だけを許す | Accepted |
