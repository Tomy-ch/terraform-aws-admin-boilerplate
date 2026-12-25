> このファイルは `0106-no-aws-backup.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# ADR-0106: state Bucket と2つの出力の Bucket に、AWS Backup の backup を持たせない

- Status: Accepted
- Date: 2026-12-22
- Scope: state-backend
- Related: repository-wide/ADR-0207, state-backend/ADR-0101, state-backend/ADR-0102, state-backend/ADR-0103, state-backend/ADR-0104, state-backend/ADR-0201

## Context

AWS Prescriptive Guidance の Backend best practices は、state Bucket に版管理とあわせて AWS Backup による backup を推奨する。AWS Backup は独立したユースケースにせず、使うユースケースの内部で扱う（repository-wide/ADR-0102 (use-case-centric-scope) 決定1）。

AWS Backup の S3 の backup は、Bucket の版管理を前提とし、continuous の backup では Bucket の EventBridge への通知を要する。continuous の backup は35日までの任意の時点へ戻せ、periodic の backup は保持の期間を長く取れる。backup は object だけを持ち、Bucket Policy と Bucket の設定を持たない。SSE-KMS の object では、AWS Backup が元の鍵で復号し、vault の鍵で暗号化し直す（AWS Backup Developer Guide「Amazon S3 backups」）。vault の backup は、Vault Lock の compliance mode で、root を含むどの主体も保持の期間のあいだ消せなくなる。その lock は取り消せない（同「AWS Backup Vault Lock」）。

state Bucket の回復点は、版管理（state-backend/ADR-0102 (no-mfa-delete-or-object-lock) 決定3）と、上書きされた版を保持日数のあいだ残す lifecycle（state-backend/ADR-0103 (expire-noncurrent-state-versions)）と、state と lock file の書き込みを apply の role ごとに限る拒否（state-backend/ADR-0104 (state-object-write-deny)）が担う。state-backend/ADR-0102 は、書き込みの権限を持つ主体から state の版を守ることを意図的に捨てている。plan と apply の出力の Bucket の object は、保持日数で消える（state-backend/ADR-0201 (plan-output-bucket)）。

## Decision

1. state Bucket と plan の出力の Bucket と apply の出力の Bucket に、AWS Backup の backup plan・vault・選択を置かない。
2. 決定1 を公式推奨からの逸脱として記録する（repository-wide/ADR-0207 (default-value-policy) 決定11）。外れる対象は、AWS Prescriptive Guidance の Backend best practices の、state Bucket の AWS Backup による backup である。

## 検討した代替案

### 案A1: 同じアカウントに continuous の backup を置く

vault・vault の鍵・backup plan・選択・AWS Backup の service role を state-backend の内部に置き、35日の continuous の backup を取る。回復できる範囲は、版管理と state-backend/ADR-0103 の lifecycle が残す版と重なる。state の版を消せる主体（管理アカウントの管理者と break-glass）は、同じアカウントの vault の recovery point も消せる。state の鍵の Key Policy に AWS Backup の role を足すので、鍵の暗号操作を許す主体の集合が広がる。

### 案A2: 案A1 に Vault Lock の compliance mode を足す

管理者と root による recovery point の削除を、保持の期間のあいだ止める。lock は取り消せず、誤った保持の期間も直せない。復元の手順の確かめで作る vault と recovery point も、保持の期間のあいだ消せない。

### 案A3: 案A2 に、別のアカウント（log-archive）の vault への写しを足す

管理アカウントの侵害からも state を戻せる。log-archive に vault・vault の鍵・写しの受けの権限を置き、アカウントをまたぐ写しの配線を足す。これは別の場所に写しを持つ DR の判断であり、このユースケースは DR を範囲に含めない（README の unsupported の、state Bucket のリージョン間の複製）。

### 評価

| 評価軸 | 案A1 | 案A2 | 案A3 | 採用案 |
| --- | --- | --- | --- | --- |
| Security | 中（鍵の主体が広がる） | 中 | 高 | 中 |
| Testability | 低（復元の確かめに実環境が要る） | 低（確かめの vault を消せない） | 低 | 高 |
| Contract Clarity | 中 | 中 | 中 | 高 |
| Maintainability | 低 | 低（lock を直せない） | 低 | 高 |
| Scope Control | 中 | 中 | 低（DR に及ぶ） | 高 |

評価軸の定義は repository-wide/ADR-0101 (architecture-principles) を参照する。

## 意図的に捨てるもの

版管理と lifecycle の外に、state と出力の独立した写しを持つこと。管理アカウントの管理者・root・アカウントの侵害による state の版の削除から、state を戻すこと。

## 保証範囲

- 保証すること: なし。本 ADR は backup を持たないことを決める
- 保証しないこと: 保持日数を過ぎた版、版を消せる主体が消した版、Bucket ごと失われた state の回復

## 検証方法

- 3つの Bucket を持つ module（`modules/s3`、`internal/plan-output`、`internal/service-backend`）に AWS Backup の resource が無い。これを見る検査は無い（backup を足す変更は本 ADR の改定を伴う）

## 影響

state の回復は、版管理と保持日数の範囲に限られる。保持日数を過ぎたか、管理者が版を消したときは、state の取り込み（import）で作り直す。

## 見直し条件

- 組織の Backup policy か、アカウントをまたぐ backup を入れるとき（案A3 の前提が変わったとき）
- state の喪失か、版の削除の事故が起きたとき
- DR を v1.0 の範囲に入れるとき
- 管理者・root・アカウントの侵害からの state の回復を要件にするとき
