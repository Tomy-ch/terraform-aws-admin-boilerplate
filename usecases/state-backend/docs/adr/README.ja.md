> このファイルは `README.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# Architecture Decision Records (state-backend)

`state-backend` ユースケースにだけ適用される設計判断。repository-wide の ADR は [`docs/adr/`](../../../../docs/adr/README.ja.md) が持ち、配置と番号は [ADR-0001](../../../../docs/adr/0001-adr-process-and-placement.md) に従う。

## 一覧

### 00 配置

| ID | タイトル | Status |
| --- | --- | --- |
| [0001](0001-management-account-placement.ja.md) | 管理アカウント自身の state Bucket を管理アカウントに置く | Accepted |
| [0002](0002-service-state-backend.ja.md) | サービス基盤のリポジトリの state と出力の Bucket と鍵を、専用の internal module で払い出す | Accepted |

### 01 state の保護

| ID | タイトル | Status |
| --- | --- | --- |
| [0101](0101-sse-kms-with-state-key.ja.md) | state Bucket を state の鍵による SSE-KMS で暗号化し、backend が鍵の ARN を名指す | Accepted |
| [0102](0102-no-mfa-delete-or-object-lock.ja.md) | state Bucket に MFA delete と Object Lock を掛けない | Accepted |
| [0103](0103-expire-noncurrent-state-versions.ja.md) | state Bucket の上書きされた版を、保持日数で消す | Accepted |
| [0104](0104-state-object-write-deny.ja.md) | state Bucket の object の書き込みを、Bucket Policy で CI の role と key と操作の組に限る | Accepted |
| [0105](0105-no-server-access-logs.ja.md) | state Bucket と2つの出力の Bucket に、S3 サーバーアクセスログを持たせない | Accepted |
| [0106](0106-no-aws-backup.ja.md) | state Bucket と2つの出力の Bucket に、AWS Backup の backup を持たせない | Accepted |

### 02 plan の出力

| ID | タイトル | Status |
| --- | --- | --- |
| [0201](0201-plan-output-bucket.ja.md) | CI の plan と apply の出力を、保持日数で消える専用の Bucket に置く | Accepted |
