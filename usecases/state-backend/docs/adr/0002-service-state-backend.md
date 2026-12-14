# ADR-0002: サービス基盤のリポジトリの state と出力の Bucket と鍵を、専用の internal module で払い出す

- Status: Accepted
- Date: 2026-12-12
- Scope: state-backend
- Related: repository-wide/ADR-0602, repository-wide/ADR-0604, repository-wide/ADR-0605, state-backend/ADR-0101, state-backend/ADR-0102, state-backend/ADR-0103, state-backend/ADR-0104, state-backend/ADR-0105, state-backend/ADR-0201, deployment-identity/ADR-0003

## Context

repository-wide/ADR-0604 (state-split-by-apply-role) 決定14-16 は、dev・stg・prd・sandbox の各 identity root が、サービス基盤のリポジトリのために state Bucket・plan の出力の Bucket・apply の出力の Bucket と、state の鍵・出力の鍵を払い出すと決める。

この usecase の今の構成は、本リポジトリの2つの root と5つの CI の role の ARN を入力で受け、3つの Bucket と2本の鍵を組み立てる。role 自体は `deployment-identity` が作る。bucket policy と Key Policy は、本リポジトリの固定の key（repository-wide/ADR-0604 (state-split-by-apply-role) 決定7）と、管理側の bootstrap の初回の例外（repository-wide/ADR-0602 (bootstrap-and-ci-authentication) 決定9）を前提にしている。

## Decision

1. dev・stg・prd・sandbox の identity root の本 usecase が、サービス基盤のリポジトリの state Bucket・plan の出力の Bucket・apply の出力の Bucket を1つずつと、state の鍵と出力の鍵を1本ずつ払い出す。管理・security・log-archive の identity root には置かない。
2. 払い出しは専用の internal module が持つ。本リポジトリの3つの Bucket と2本の鍵を組み立てる構成を、2回呼ぶ形をとらない。出力の Bucket には既存の `internal/plan-output` を使ってよい。
3. 払い出す Bucket と鍵には、state の暗号化と版の保持について state-backend/ADR-0101 (sse-kms-with-state-key)・ADR-0102 (no-mfa-delete-or-object-lock)・ADR-0103 (expire-noncurrent-state-versions)・ADR-0104 (state-object-write-deny) を、サーバーアクセスログについて state-backend/ADR-0105 (no-server-access-logs) を、出力の暗号化・保持・読み手について state-backend/ADR-0201 (plan-output-bucket) の該当する決定を当てる。本リポジトリの bootstrap の初回の例外と固定の key は当てない。
4. サービス基盤のリポジトリが使う state と lock の object の範囲を払い出しの契約に明示し、払い出した state Bucket の bucket policy で、書き手・対象・操作を組で限る。通常の apply で契約の state と lock の object を読み書きするのは、サービス基盤のリポジトリの CI の apply の backend の role（deployment-identity/ADR-0003 (service-ci-roles) 決定1）とする。lock の解除の role には、契約で特定した lock の object の一覧・読み取り・削除だけを許し、state の本体への書き込みと版の削除を許さない。払い出した plan の出力の書き手は plan の role、apply の出力の書き手は backend の role とし、それぞれの出力の object に限る。払い出した出力の Bucket の object の削除を拒む。サービス基盤の資源の role と本リポジトリの CI の role に、払い出した Bucket の object の読み書きを許さない。
5. 名前で区別する対象は、Bucket の名前と鍵の alias とする。払い出す Bucket の名前と鍵の alias は、本リポジトリの Bucket の名前と鍵の alias と交わらない。
6. 既存の環境では、払い出す state の鍵と出力の鍵を作る apply-identity の role の権限を、その鍵を作る時点までに有効にする。権限を足す変更と鍵を作る変更は、同じ昇格に入れてよい（deployment-identity/ADR-0201 決定3）。
7. 決定1で払い出す state の鍵と出力の鍵は、決定2の専用 internal module が、`aws_kms_key.policy` に最終の Key Policy を指定して作る。最初の `CreateKey` からこの文書を持たせ、同じ鍵を指す `aws_kms_key_policy` を置かない。決定3が state-backend/ADR-0201 決定5から引き継ぐのは出力の暗号化の要件である。払い出す出力の鍵の作成方式は本決定が、alias の区別は決定5が定める。

    2本とも AWS KMS の鍵素材を使う、有効な単一リージョンの対称暗号化鍵とする。鍵仕様は `SYMMETRIC_DEFAULT`、用途は `ENCRYPT_DECRYPT`、自動回転は有効、回転期間は365日、削除待機期間は30日とする。作成・policy 更新で lockout safety check を迂回しない。各鍵に専用の alias を1つ置く。state と出力の鍵を分け、出力の2つの Bucket は1本の出力の鍵を共有する。決定3が取り込む SSE-KMS、SSE-C の拒否、S3 Bucket Key を使わないこと、出力の保持と読み手の要件を引き継ぐ。

    Key Policy の Allow は次の組に限る。

    - 本リポジトリの plan role と apply-identity role に、鍵を読む `kms:DescribeKey`、`kms:GetKeyPolicy`、`kms:GetKeyRotationStatus`、`kms:ListResourceTags` を許す。apply-identity role には、鍵の設定を管理する `kms:PutKeyPolicy`、`kms:EnableKeyRotation` と、alias 作成に必要な鍵側の `kms:CreateAlias` も許す。`kms:CreateKey` と alias 側の `kms:CreateAlias` は IAM 側で扱う。`kms:ListAliases` も既存の IAM の読み取りに従う。
    - サービス基盤の plan role には、契約で読む state object の `kms:Decrypt` を許す。apply の backend role には、契約で読み書きする state と lock の object の `kms:Decrypt` と `kms:GenerateDataKey` を許す。lock の解除 role には、契約で特定する lock object の `kms:Decrypt` だけを許す。
    - 出力の鍵では、サービス基盤の plan role と apply の backend role に、それぞれの出力 Bucket のうち、その role が書く object の `kms:GenerateDataKey` と `kms:Decrypt` を許す。人の読み手には、state-backend/ADR-0201 決定10の permission set の role に限り、両方の出力 Bucket の object の `kms:Decrypt` だけを許す。同決定の `kms:CallerAccount` と `aws:PrincipalArn` の条件を引き継ぐ。
    - 以上の暗号操作は `kms:ViaService` で当該リージョンの S3 経由に限り、`kms:EncryptionContext:aws:s3:arn` で契約の object に限る。出力の書き手と object の範囲は Bucket Policy と同じ宣言から組む。
    - 回復用には鍵のアカウントの root を Principal とする委任を1文だけ置く。`ArnEquals` の `aws:PrincipalArn` は同じアカウントの break-glass role の完全な ARN 1本とする。Key Policy の特定・読出し・修復に使う Action は `kms:DescribeKey`、`kms:GetKeyPolicy`、`kms:PutKeyPolicy` に限る。break-glass role の IAM 側にも対象の鍵でこの操作を許す。

    条件のないアカウント委任は置かない。払い出した鍵について、サービス基盤の資源の role と本リポジトリの CI role に暗号操作を、いずれの CI role にも `kms:ScheduleKeyDeletion` を許さない。本リポジトリの workload の apply role と、その usecase の boundary が付く role に、払い出した鍵の管理を許さない。
8. 決定7 を公式推奨からの逸脱として下に記録する（repository-wide/ADR-0207 (default-value-policy) 決定11）。
9. 本 usecase の呼び出し元は、サービス基盤のリポジトリへ backend 一式を払い出すかを、既定値を持たず null を許さない真偽値の入力 `provision_service` で明示する。`true` は `env` が dev・stg・prd・sandbox のいずれかで、`service` が払い出し先を指定する場合に限る。`false` のとき `service` は null に限る。決定2の専用 internal module は `true` のときに1つだけ置く。その個数は `service` の属性および role の ARN に依存させない。払い出す名前に固有の制約は払い出す呼び出しに適用する。
10. 決定1の4つの identity root は `provision_service` に `true` を、管理・security・log-archive の identity root と、本リポジトリ用の backend の作成と破棄を確かめる複製は `false` を指定する。複製は `env` に sandbox を使う。

## 検討した代替案

### 案A: 本リポジトリの3つの Bucket と2本の鍵を組み立てる構成を、もう1回呼ぶ

コードを足さずに済む。ただしその構成は本リポジトリの5つの role の ARN、固定の key、bootstrap の初回の例外を前提にしており、サービス基盤のリポジトリの role の組と key の範囲に合わない。前提を入力の切り替えで抱えると、repository-wide/ADR-0102 (use-case-centric-scope) 決定15 の切り替えに当たる。

### 案B: 本リポジトリの state Bucket の中の key として分ける

Bucket と鍵が増えない。ただし本リポジトリの state の鍵の Key Policy と state Bucket の bucket policy に、サービス基盤のリポジトリの role を加えることになり、repository-wide/ADR-0604 (state-split-by-apply-role) 決定16 の境界が resource policy の key の条件だけに掛かる。

## 保証範囲

- 保証すること: なし。決定1-5 の検査は未配線で、払い出しを置く変更が作る（検証方法）
- 保証しないこと: サービス基盤のリポジトリの中の state の分け方と lock（repository-wide/ADR-0604 (state-split-by-apply-role) 決定14）

## 検証方法

- Policy Test（未配線）: 払い出した state Bucket の bucket policy が、書き手・対象・操作の組を決定4 のとおりに限り、lock の解除の role の state の本体への書き込みと版の削除を拒むこと。払い出した出力の Bucket の object の削除を拒むこと。本リポジトリの CI の role に払い出した Bucket の object の読み書きが無く、払い出した state の鍵と出力の鍵の Key Policy の暗号の操作の許可先に、本リポジトリの CI の role が無いこと（決定4、repository-wide/ADR-0604 (state-split-by-apply-role) 決定16）。資源の role に、払い出した Bucket の object の読み書きと、払い出した鍵の暗号の操作が無いこと（決定4・7）
- Unit Test（未配線）: 払い出しの資源を dev・stg・prd・sandbox の identity root だけが持つこと、Bucket の名前と鍵の alias が本リポジトリのものと交わらないこと、暗号化・版の保持・保持日数（決定1・3・5）
- Contract Test で決定9の入力の型・必須性と `env`・`provision_service`・`service` の許される組を検査する。Unit Test で決定10の4つの identity root に払い出しの3 Bucket・2鍵があり、ほかの3つの identity root と複製には払い出しの資源がないことを検査する。
- 本リポジトリ用の backend の複製は、払い出した鍵の実環境試験を担わない。払い出した鍵の作成、許可と拒否、role の再作成後の挙動および break-glass role による Key Policy の回復は、常設の sandbox の払い出しを使う受け入れで確かめる。受け入れが済むまで、これらの実環境での成立は保証しない。

## 公式推奨からの逸脱

- **外れる対象。** KMS Developer Guide の “Default key policy” が示す、鍵のアカウントに `kms:*` を許し IAM に権限を委任する既定の文を、払い出す2本の鍵には置かない。管理の通常経路は role を直接指定し、アカウントへの委任は決定7の回復用の1文に限る。出典が示すのは既定の構成であり、条件付きの回復文を AWS が推奨するとの根拠には用いない。
- **理由とユースケース上の制約。** repository-wide/ADR-0604 決定16は、払い出した鍵の設定を管理する CI を本リポジトリの apply-identity role に限る。一方、workload の apply role は鍵の性質を条件に `key/*` を管理できる。既定の委任で作成すると、最終文書を置く前にその IAM Allow が払い出す鍵にも届きうる。alias に基づく拒否では、alias を付ける前の期間を覆えない。
- **Security への影響。** 作成時点で管理者・利用者・回復の委任先が決まる。通常の IAM Allow の追加だけでは、委任先の外に鍵の利用者を増やせない。`PutKeyPolicy` を持つ apply-identity role と break-glass role は将来の許可を書き換えられるため、両 role の信頼条件と管理権限がこの境界の一部となる。
- **Availability への影響。** role の直接指定が再作成後に効かなくなる場合、該当する管理・読み書き・解除が止まる。回復用の委任と IAM 側の Allow の双方が成立する間に Key Policy の主体を更新する。受け入れで確認するまで、同名再作成で権限が残ることも、失われた権限を回復できることも保証しない。
- **Cost への影響。** この作成方式による常設鍵の追加はなく、鍵は決定1の2本である。増えるのは専用 module の鍵設定、層・plan の検査、sandbox の複製と回復手順を保守する費用である。実料金は未確認。
- **代替案。** 既定の委任を残して alias で拒否する案は、作成直後を覆えない。所有 tag で管理範囲を分ける案は、鍵作成時の条件に加え、tag を付与・変更できる主体まで境界として設計する必要がある。既存の workload の権限と tag 書き込み権限を広げずに決定16を満たす方式として、初回から最終文書を持つ方式を採る。
- **見直し条件。** 作成の時点から払い出す鍵を識別でき、後から権限主体が書き換えられない IAM 条件が使えるようになったとき、または Provider の作成順・必要な API が変わったときに見直す。条件付き委任で正の回復試験が通らない、別 role が同じ操作に成功する、または再作成後の修復が成立しない場合は、この回復方式での昇格を止めて決定を見直す。

## 見直し条件

- サービス基盤のリポジトリが、state の範囲を払い出しの契約の外に広げる必要を持った場合
