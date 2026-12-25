> このファイルは `0201-ledger-key.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# ADR-0201: 記録の鍵をこのユースケースが持ち、plan の書き手にデータ鍵の生成だけを、apply の書き手に生成と復号を、読み手に復号だけを許す

- Status: Accepted
- Date: 2026-12-15
- Scope: ops-ledger
- Related: repository-wide/ADR-0301 (least-privilege-policy), repository-wide/ADR-0606 (out-of-band-aws-operations), ops-ledger/ADR-0102 (ledger-bucket-policy)

## Context

記録は customer managed key で暗号化する（Security Hub S3.17）。書き手の多くは log-archive と別のアカウントの role で、KMS は別のアカウントの主体に、Key Policy と主体のアカウントの IAM policy の両方の許可を求める（repository-wide/ADR-0301 (least-privilege-policy) 決定12 の但し書き）。KMS は、Key Policy の主体が在って見えることを求める（AWS KMS API Reference「PutKeyPolicy」）。`modules/kms` は、別のアカウントの role に、S3 を経た復号（`cross_account_s3_readers`）と、S3 を経たデータ鍵の生成（`cross_account_s3_writers`）を、同じアカウントの role に、S3 を経たデータ鍵の生成だけ（`access = "write"`）・生成と復号（`access = "read-write"`）・復号だけ（`access = "read"`）を、接頭辞の下の object に限って許す。別のアカウントの identity root は、記録の鍵の ARN を alias の ARN から DescribeKey で引く（deployment-identity/ADR-0201 決定24。`modules/kms` の `describe_key_accounts`）。Bucket Key を使うと、暗号化コンテキストが Bucket の ARN になり、KMS の CloudTrail に object ごとの記録が残らない。

## Decision

1. 記録の鍵を、このユースケースが `modules/kms` で持つ。アクセスログの Log Group の鍵は別に持つ。手元の経路の記録の Bucket（ops-ledger/ADR-0001 決定1）には、別の鍵（alias `<project>-<env>-ops-local`）を持ち、その Bucket の既定の暗号化はその鍵の SSE-KMS とし、Bucket Key を使わない（決定3 と同じ）。
2. 鍵の利用者を、その鍵の Bucket の書き手と読み手から、次のように組む。CI の記録の鍵は入力 `writers` と `readers` から、手元の経路の記録の鍵は入力 `local_writers` から組み、`local_writers` の role は apply の書き手と同じ形（S3 を経たデータ鍵の生成と復号を、その env の key の接頭辞の下に。同じアカウントか別のアカウントかで、下の項の形を使う）にする。CI の記録の鍵は break-glass の role を名指さず、手元の経路の記録の鍵は CI の role を名指さない。手元の経路の記録の鍵には、別のアカウントの root への `kms:DescribeKey` を許さない（手元の経路は鍵の ARN を出力から受ける）。
   - log-archive と同じアカウントの書き手: S3 を経たデータ鍵の生成（`users.roles` の `via = "s3"`・`access = "write"`）を、その env の key の接頭辞の下に。apply の書き手には、同じ接頭辞の下の S3 を経た復号も許す（`access = "read-write"`。ops-ledger/ADR-0102 (ledger-bucket-policy) 決定3）。plan の書き手には復号を許さない
   - 別のアカウントの書き手: S3 を経たデータ鍵の生成（`cross_account_s3_writers`）を、その env の key の接頭辞の下に。apply の書き手には、同じ接頭辞の下の S3 を経た復号（`cross_account_s3_readers`）も許す。plan の書き手には復号を許さない
   - log-archive と同じアカウントの読み手: S3 を経た復号だけ（`users.roles` の `via = "s3"`・`access = "read"`・`object_prefixes`）を、その env の key の接頭辞の下に
   - 別のアカウントの読み手: S3 を経た復号だけ（`cross_account_s3_readers`）を、その env の key の接頭辞の下に
   - 書き手と読み手の、log-archive と別のアカウントの root に、記録の鍵の alias を指した `kms:DescribeKey` だけを許す（`describe_key_accounts`。条件 `kms:RequestAlias`）。暗号操作を許さない
3. Bucket の既定の暗号化は、この鍵の SSE-KMS とし、Bucket Key を使わない。
4. 書き手と読み手の role は、在った後に名指す。同じ role を `writers` と `readers` の両方に置かない（plan の書き手に復号が付く）。apply の書き手の復号は、`readers` を経ずに決定2 が与える。この入力の検査は、鍵の書き込みより前に落とす。
5. 書き手は単一の PutObject で書く。単一の SSE-KMS の PutObject に要る KMS の Action は、データ鍵の生成だけである（Amazon S3 User Guide「[Using server-side encryption with AWS KMS keys (SSE-KMS)](https://docs.aws.amazon.com/AmazonS3/latest/userguide/UsingKMSEncryption.html)」）。multipart の書き込みは復号も要るので、plan の書き手はできない。このユースケースを env から呼ぶのは、各 env の identity root が ops-migrate の role を作った後（段1）とし、別のアカウントの identity root が記録の鍵の文を置く段2 は、このユースケースの apply の後とする（deployment-identity/ADR-0201 決定24）。

## 検討した代替案

### 案A: Bucket Key を使う

KMS の要求が減るが、KMS の CloudTrail に object ごとの記録が残らない。監査の証跡の Bucket で、その記録を失う。採らない。

### 案B: plan の書き手にも復号を許す

plan は manifest を書くだけで、記録を読まない。復号を足すと、plan の session が他の実行 ID の記録を読める。採らない。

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

- 保証すること: 鍵の利用者が決定2 の分け方であること。手元の経路の記録の鍵の利用者が `local_writers` の role だけであること。Bucket の既定の暗号化が、この鍵の SSE-KMS で Bucket Key を使わないこと
- 保証しないこと: 書き手と読み手の IAM policy が、Key Policy と同じ許可を持つこと（書き手の role を持つ `deployment-identity` が見る）。実際の要求で、単一の PutObject がデータ鍵の生成だけの許可で通ること（公式の記述に依り、最初の dev の ops-plan の起動で確かめる）

## 検証方法

- Unit Test（`tests/ledger.tftest.hcl` の `key_users`）: 鍵の利用者の文の分け方。手元の経路の記録の鍵の利用者の文（同じ試験と `PLAN-OPL-05`）
- Policy Test（`PLAN-KMS-03`・`12`・`13`）: 別のアカウントの書き手と読み手の文が、宣言の Key Policy の決まった形に限られること。同じアカウントの読み手の接頭辞の文が、宣言の Key Policy（`kms_key_policy.prefix_readers`）の決まった形に限られること。alias 越しの DescribeKey の文が、宣言の Key Policy（`kms_key_policy.cross_account_describers`）の決まった形に限られること
- `modules/kms` の Unit Test: `cross_account_s3_writers` の文の形と、同じアカウントの role を拒むこと。`access = "read"` の接頭辞の文の形
- Unit Test（`internal/ledger-bucket/tests/policy.tftest.hcl`）: 同じアカウントの読み手を受けることと、書き手と兼ねる読み手を拒むこと

## 影響

- 書き手の role の IAM policy に、この鍵の暗号化の許可が要る（repository-wide/ADR-0301 (least-privilege-policy) 決定12 の但し書き）。

## 見直し条件

- KMS の要求の費用が問題になったとき（案A を比べ直す）
