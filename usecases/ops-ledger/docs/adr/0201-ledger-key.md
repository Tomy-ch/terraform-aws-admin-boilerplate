# ADR-0201: 記録の鍵をこのユースケースが持ち、書き手にデータ鍵の生成だけを、読み手に復号だけを許す

- Status: Accepted
- Date: 2026-12-15
- Scope: ops-ledger
- Related: repository-wide/ADR-0301 (least-privilege-policy), repository-wide/ADR-0606 (out-of-band-aws-operations), ops-ledger/ADR-0102 (ledger-bucket-policy)

## Context

記録は customer managed key で暗号化する（Security Hub S3.17）。書き手の多くは log-archive と別のアカウントの role で、KMS は別のアカウントの主体に、Key Policy と主体のアカウントの IAM policy の両方の許可を求める（repository-wide/ADR-0301 (least-privilege-policy) 決定12 の但し書き）。KMS は、Key Policy の主体が在って見えることを求める（AWS KMS API Reference「PutKeyPolicy」）。`modules/kms` は、別のアカウントの role に、S3 を経た復号（`cross_account_s3_readers`）と、S3 を経たデータ鍵の生成（`cross_account_s3_writers`）を、同じアカウントの role に、S3 を経たデータ鍵の生成だけ（`access = "write"`）を、接頭辞の下の object に限って許す。Bucket Key を使うと、暗号化コンテキストが Bucket の ARN になり、KMS の CloudTrail に object ごとの記録が残らない。

## Decision

1. 記録の鍵を、このユースケースが `modules/kms` で持つ。アクセスログの Log Group の鍵は別に持つ。
2. 鍵の利用者を、入力 `writers` と `readers` から次のように組む。
   - log-archive と同じアカウントの書き手: S3 を経たデータ鍵の生成だけ（`users.roles` の `via = "s3"`・`access = "write"`）を、その env の key の接頭辞の下に。復号を許さない
   - 別のアカウントの書き手: S3 を経たデータ鍵の生成だけ（`cross_account_s3_writers`）を、その env の key の接頭辞の下に。復号を許さない
   - 別のアカウントの読み手: S3 を経た復号だけ（`cross_account_s3_readers`）を、その env の key の接頭辞の下に
   - log-archive と同じアカウントの読み手は受けない。`modules/kms` は、同じアカウントの role に、接頭辞の下の復号だけを許す形を持たない
3. Bucket の既定の暗号化は、この鍵の SSE-KMS とし、Bucket Key を使わない。
4. 書き手と読み手の role は、在った後に名指す。同じ role を書き手と読み手の両方に置かない（書き手に復号が付く）。この入力の検査は、鍵の書き込みより前に落とす。
5. 書き手は単一の PutObject で書く。データ鍵の生成だけでは、multipart の書き込み（復号も要る）はできない。単一の SSE-KMS の PutObject に要る KMS の Action は、Amazon S3 User Guide がデータ鍵の生成を挙げ、API Reference が復号も挙げていて、食い違う。書き手の role を作る変更で、実際の要求で確かめ、復号が要るなら書き手にも復号を許すかを決め直す。このユースケースを env から呼ぶのは、ops-migrate の role を作った後とする。

## 検討した代替案

### 案A: Bucket Key を使う

KMS の要求が減るが、KMS の CloudTrail に object ごとの記録が残らない。監査の証跡の Bucket で、その記録を失う。採らない。

### 案B: 別のアカウントの書き手に、復号も許す

書き手が他の env の記録を読めなくても、ops-migrate は自分の env の記録を読むために読み手の role を使う。書き手に復号は要らない。採らない。

### 評価

| 評価軸 | 案A | 案B | 採用案 |
| --- | --- | --- | --- |
| Security | 中 | 低 | 高 |
| Testability | 高 | 高 | 高 |
| Contract Clarity | 高 | 中 | 高 |
| Maintainability | 高 | 高 | 高 |
| Scope Control | 高 | 中 | 高 |

評価軸の定義は repository-wide/ADR-0101 (architecture-principles) を参照する。

## 意図的に捨てるもの

- Bucket Key による KMS の要求の削減

## 保証範囲

- 保証すること: 鍵の利用者が決定2 の分け方であること。Bucket の既定の暗号化が、この鍵の SSE-KMS で Bucket Key を使わないこと
- 保証しないこと: 単一の PutObject が、データ鍵の生成だけの許可で通ること（決定5）。書き手と読み手の IAM policy が、Key Policy と同じ許可を持つこと（書き手の role を持つ `deployment-identity` が見る）

## 検証方法

- Unit Test（`tests/ledger.tftest.hcl` の `key_users`）: 鍵の利用者の文の分け方
- Policy Test（`PLAN-KMS-03`）: 別のアカウントの書き手と読み手の文が、宣言の Key Policy の決まった形に限られること
- `modules/kms` の Unit Test: `cross_account_s3_writers` の文の形と、同じアカウントの role を拒むこと
- Unit Test（`internal/ledger-bucket/tests/policy.tftest.hcl`）: 同じアカウントの読み手と、書き手と兼ねる読み手を拒むこと

## 影響

- 書き手の role の IAM policy に、この鍵の暗号化の許可が要る（repository-wide/ADR-0301 (least-privilege-policy) 決定12 の但し書き）。

## 見直し条件

- KMS の要求の費用が問題になったとき（案A を比べ直す）
