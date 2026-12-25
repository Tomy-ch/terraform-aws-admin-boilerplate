> このファイルは `0104-guardduty-finding-export.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# ADR-0104: GuardDuty の finding を、使うリージョンの委任管理者の detector から、log-archive の保管庫へ書き出す

- Status: Accepted
- Date: 2026-12-10
- Scope: security-tooling
- Related: repository-wide/ADR-0207, repository-wide/ADR-0209, repository-wide/ADR-0301, audit-evidence/ADR-0102, audit-evidence/ADR-0106, audit-evidence/ADR-0201, security-tooling/ADR-0103, security-tooling/ADR-0201, deployment-identity/ADR-0201

## Context

GuardDuty は、生成した finding を 90 日だけ持つ（GuardDuty User Guide「Exporting generated findings to Amazon S3」）。AWS SRA の checklist は "GuardDuty findings MUST be exported to a central S3 bucket in the Log Archive account for retention and encrypted with a customer managed KMS key." と書き、Security Tooling account の頁は "Export GuardDuty findings to a central S3 bucket in the Log Archive account for retention beyond 90 days." と書く。

書き出しの設定（publishing destination）は、リージョンごとに detector に置く。委任管理者のアカウントに置いた設定は、同じリージョンのメンバーのアカウントの finding も同じ先へ書き出す。Bucket と鍵は同じリージョンでなければならず、同じ Bucket と鍵の組を、どのリージョンの書き出しにも使える（同 User Guide）。GuardDuty の委任管理者は、使うリージョン（provider の region と us-east-1）で security のアカウントに指定している（repository-wide/ADR-0209 (default-regions-for-regional-controls)）。detector は、組織の設定が作り、このリポジトリの Terraform は作らない。

書き出しを受ける側は、log-archive の audit-evidence の GuardDuty の受けの Bucket と証跡の鍵で、受けの Bucket は同じリージョンの複製で保管庫（Object Lock の Bucket）へ運ぶ（audit-evidence/ADR-0106 (config-landing-bucket)）。受けの Bucket の Bucket Policy と鍵の Key Policy は、`writers.guardduty` で渡した detector の ARN からの書き込みだけを許す（audit-evidence/ADR-0102 (archive-bucket-policy)、audit-evidence/ADR-0201 (archive-key)）。受けの Bucket も保管庫も、サービスでない主体の `s3:PutObject` を拒む（受けの Bucket は folder の key だけを、log-archive の CI の apply の role に許す）。

公式の頁は、書き出しの前に `AWSLogs/<account>/GuardDuty/<Region>` の folder を作ると書き（"GuardDuty does not create any folders on your behalf."）、書き出しを設定する主体に GuardDuty の Action のほか `s3:GetBucketLocation` と `s3:PutObject` を求める。Object Lock には触れない。AWS Config は、Object Lock の既定の保持を持つ同じ保管庫へ配信できなかった（audit-evidence/ADR-0106 (config-landing-bucket)）。2026-12-12 の作成の失敗では、受けの Bucket のアクセスログに、GuardDuty の service principal の `REST.GET.LOCATION`（200）と `REST.HEAD.BUCKET`（403 `AccessDenied`）が在り、`PutObject` と KMS の呼び出しは無かった。`HeadBucket` に要る `s3:ListBucket` は、公式の頁の Bucket Policy の例に無い。受けの Bucket に他の Allow と同じ要求元の条件で `s3:ListBucket` を許した後も、11:01Z と 11:06Z の再試行で書き出し先の作成は失敗した。11:01:28Z には ap-northeast-1 の作成要求と同じ秒に `REST.HEAD.BUCKET` の 403 が、11:06:04Z には両リージョンの作成要求と同じ秒に key `AWSLogs/` への 0 byte の `REST.PUT.OBJECT` の 403 が記録された。PUT がどちらの作成要求に対応するかは特定できない。当時の GuardDuty の書き込みの Allow は `AWSLogs/<security のアカウント>/GuardDuty/*` に限られ、key `AWSLogs/` はその範囲外だった（audit-evidence/ADR-0102 の Context）。

この ADR は、どのリージョンの finding を、どこへ、誰の権限で書き出し、書き出せていることを何で知るかを決める。

## Decision

1. 使うリージョン（`modules/default-regions` の `used_by_partition`）のそれぞれで、security のアカウントの detector に書き出し先を1つ置く。detector は data source で読み、作らない。そのリージョンに detector が無ければ plan で止まる。`used_by_partition` が持たない partition では plan を止める。
   このリポジトリの開発に使う組織では、有効化の policy が GuardDuty を止める間、書き出し先を置かない（「このリポジトリの運用」）。 <!-- sample:line -->
2. 書き出し先は、log-archive の GuardDuty の受けの Bucket（audit-evidence/ADR-0106。入力 `finding_export_bucket_name`）と証跡の鍵（入力 `archive` の `kms_key_arn`）とする。受けの Bucket は Object Lock を持たず、同じリージョンの複製で保管庫へ運ぶ。保管庫は Object Lock の既定の保持を持ち、GuardDuty User Guide はその Bucket への書き出しに触れない。GuardDuty User Guide は、書き出しの前に `AWSLogs/<account>/GuardDuty/<Region>` の folder を作り、GuardDuty は folder を作らないと書く。保管庫はサービスでない主体の書き込みを拒むので folder を置けず、folder は audit-evidence が受けの Bucket に置く。書き出し先の ARN に prefix は置かない。書き出された finding を保管庫へ運ぶために受けの Bucket に置く複製ルールと、その対象のアカウントごとの prefix は、audit-evidence/ADR-0106 決定3に従う。メンバーの finding で観測した key は同 ADR の Context に記す。受けの Bucket で GuardDuty に許す `s3:PutObject` の Resource と要求元の条件は audit-evidence/ADR-0102 決定2が定める。tag は付けない。
3. 保持は、複製の先の保管庫の既定の保持（audit-evidence の `retention_days`）に乗せ、この usecase は保持の入力を持たない。受けの Bucket に書かれてから複製されるまでの間、finding の object は WORM でない（audit-evidence/ADR-0106「意図的に捨てるもの」）。
4. security の CI の apply の role に、書き出し先の作成・更新・削除と、書き出し先と detector の読み取りと、受けの Bucket の `s3:GetBucketLocation` と `AWSLogs/<security のアカウント>/GuardDuty/*` の `s3:PutObject` を与える（deployment-identity/ADR-0201 (enumerated-permissions) 決定13）。GuardDuty User Guide は、書き出しを設定する主体にこの2つを求める。受けの Bucket の Bucket Policy は、この role を許さない。`guardduty:TagResource` は与えない。
5. 書き出せていることは、人が `make setup-security-tooling-export-check` で、使うリージョンごとに書き出し先が1つで状態が `PUBLISHING` で宛先が受けの Bucket の ARN と一致することを読み、log-archive のアカウントで保管庫の replica を読んで確かめる。sample finding は作らない。

## 検討した代替案

### 案A: 保管庫へ直接書かせる

GuardDuty の書き出し先を、Object Lock の既定の保持を持つ保管庫に向ける。受けの Bucket・複製の role・alarm が要らず、finding は書かれた時から WORM である。保管庫はサービスでない主体の書き込みを拒むので、公式が書き出しの前に求める folder を置けない。GuardDuty User Guide は Object Lock の既定の保持を持つ Bucket への書き出しに触れず、同じ保管庫へ Config は配信できない（audit-evidence/ADR-0106）。

### 案B: provider の region の detector にだけ置く

us-east-1 の委任管理者の finding とメンバーの finding が、90 日で消える。公式は書き出しの設定をリージョンごとに置くと書く。

### 評価

案A は、folder を置けず、Object Lock の保管庫へ書けることを公式で確かめられない。案B は採らない。

## 意図的に捨てるもの

- 書き出し先を置く前に生まれた finding（公式は新しい finding と更新された finding を書き出すと書く）
- archived の finding（既定で書き出されない。同 User Guide）
- 使うリージョンの外と opt-in のリージョンの finding（委任管理者を指定していない）
- 書き出し先が壊れていた間の finding の送り直し（90 日の内なら GuardDuty に残る）

## 保証範囲

- 保証すること（Unit Test、層の検査、deployment-identity の Unit Test、Policy Test）
  - 使うリージョンのそれぞれに書き出し先が1つで、そのリージョンの detector を指し、宛先が入力 `finding_export_bucket_name` の Bucket の ARN（prefix なし）と証跡の鍵で、tag を持たないこと
  - security の CI の apply の role が、宛先の受けの Bucket の `s3:GetBucketLocation` と、`AWSLogs/<security のアカウント>/GuardDuty/*` の `s3:PutObject` を持つこと（deployment-identity の Unit Test）
  - 集合が provider の region に追随すること（provider の region が us-east-1 なら1つ）。`used_by_partition` が持たない partition で plan が止まること
  - security の CI の role の書き出し先の権限が、決定4 の Action と、このアカウントの detector と書き出し先の ARN（resource 型を持たない `CreatePublishingDestination` と `ListDetectors` は `*`）に限り、plan と apply の role の Deny が使うリージョンの外の要求を拒むこと（repository-wide/ADR-0209 決定4）
  - `env/security` と `env/log-archive` の workload root の mock の plan について、次の値が `conftest/plan/decl.json` の期待値と一致すること（Policy Test）
    - `env/security` では、宣言した各リージョンに GuardDuty の書き出し先が1つずつあり、その `destination_arn` が、宣言した log-archive の GuardDuty の受けの Bucket の ARN と一致すること
    - `env/log-archive` では、GuardDuty の受けの Bucket Policy の `AWSGuardDutyWrite` の文で、`StringEquals` の `aws:SourceAccount` が宣言したアカウント ID と一致し、`aws:SourceArn` の集合が宣言した detector の ARN の集合と一致すること
- 保証しないこと
  - GuardDuty が、folder の在る受けの Bucket へ書けること。最初の finding の後に人が確かめる
  - 書き出し先の作成時に、GuardDuty が呼び手の資格情報で受けの Bucket を確認するか。失敗した試みと同じ時間帯のアクセスログには GuardDuty の service principal による要求が記録されたが、それだけでは、作成時のすべての要求の主体や順序は特定できない。呼び手の資格情報によるアクセスが必要かは未確認である。
  - 受けの Bucket に書かれてから保管庫へ複製されるまでの間、finding の object が WORM であること（audit-evidence/ADR-0106「意図的に捨てるもの」）
  - 実環境で `finding_export_bucket_name` が log-archive に置かれた GuardDuty の受けの Bucket を指すこと。Policy Test は security の mock の plan の宛先 ARN を宣言の期待値と照らす。実環境の書き出し先の宛先は決定5の手順で人が確かめる
  - log-archive が `writers.guardduty` に指定した detector の ID が、security の各リージョンの実際の detector の ID と一致すること。この2つの root の Policy Test で要求元を照らす対象は、受けの Bucket Policy の `AWSGuardDutyWrite` の文である。実環境で Bucket Policy と Key Policy が許す detector の集合と、書き出しに使う detector の集合との一致は保証しない
  - security の CI の apply の role の外の主体が、書き出し先を作り変え・消すことを拒むこと（security-tooling/ADR-0201 の SCP は書き出し先の Action を持たない）
  - 書き出された finding を人が読むこと、書き出しが止まったことを知らせること（alarm は置かない）

## 検証方法

| 決定 | Unit Test（`terraform test`、mock の plan） | plan の外 |
| --- | --- | --- |
| 1 | `internal/finding-export/tests/`: regions の各リージョンに書き出し先と detector の読みが1つずつ。空の集合とリージョンの名前でない値を拒む。`tests/export.tftest.hcl`: 集合が使うリージョン、`used_by_partition` の外の partition で止まる。`tests/notification_us_east_1.tftest.hcl`: provider の region が us-east-1 なら1つ | 書き出し先を、親の detector と同じ module に置かない分類は、層の宣言（`conftest/hcl/layer/decl.json` の `not_attachments`）が持つ。detector を Terraform で作る変更を止める検査は無い |
| 2 | 書き出し先の region・detector・宛先・鍵・種類・tag の完全一致。alias の鍵・別の partition の鍵を拒む。`tests/export.tftest.hcl`: 宛先が入力 `finding_export_bucket_name` の Bucket と `archive` の鍵 | `env/log-archive/tests/wiring.tftest.hcl` は、root が組む GuardDuty の書き手のアカウント ID と detector のリージョンの集合を見る。audit-evidence の Unit Test は、渡された書き手について、受けの Bucket Policy と Key Policy の文と folder を見る。`PLAN-AUDIT-03`・`05`・`07` は、reference の plan で、受けの Bucket の文と鍵の文の detector の集合、Deny 2文、folder の例外、失効の filter を見る。`tf-policy` は `env/security` と `env/log-archive` の workload root のどちらかの mock の plan を取得できなければ失敗する。`PLAN-GDW-00` は、結合した入力に各 root の plan がちょうど1件あることを求める。`PLAN-GDW-01` は security の各リージョンの書き出し先の `destination_arn` を、`PLAN-GDW-02` は log-archive の受けの Bucket Policy の `AWSGuardDutyWrite` の `StringEquals` にある `aws:SourceAccount` と `aws:SourceArn` の集合を、それぞれ `conftest/plan/decl.json` の期待値と照らす。 |
| 3 | — | 保管庫の保持は audit-evidence が持つ |
| 4 | deployment-identity の `tests/permissions_security.tftest.hcl` が、security-tooling の2つの policy の全文（受けの Bucket の S3 の2文を含む）と、plan と apply の role の使うリージョンの外の Deny（provider の region が us-east-1 のときも）を見る | `PLAN-REGION-01`・`02` が、region を `*` にした Allow が使うリージョンの Deny で限られることを reference の plan で見る |
| 5 | — | 入口の Go のテスト（`scripts/aws/setup`）が、状態・宛先（GuardDuty の受けの Bucket の ARN との一致）・数の判定と、書き込まないことを見る。人が security の workload の apply の後に入口を打ち、最初の finding の後に受けの Bucket のアクセスログと保管庫の replica を読む |

このリポジトリの開発に使う組織では、決定1 の行の Unit Test は、書き出し先の module の数が `guardduty_export_on` と一致することも見る。`PLAN-GDW-01` は、止める間の0件の形も受ける（「このリポジトリの運用」）。 <!-- sample:line -->

## 影響

- security の CI の role は、使うリージョンの GuardDuty の書き出し先の権限と、受けの Bucket の S3 の2つを持つ（deployment-identity/ADR-0201 決定13）
- security の workload root の job は、使うリージョンの GuardDuty の endpoint へ出る（`.github/egress.toml`）
- 書き出し先が在る間、保管庫に finding の replica が `retention_days` の間残り、消せない
- この usecase の昇格は、log-archive の workload root に GuardDuty の受けの Bucket と folder が在った後に当てる
- log-archive の `writers.guardduty` の detector を変える変更は、この usecase の集合と同じ時に当てる

<!-- sample:begin -->
## このリポジトリの運用

この節は、このリポジトリの開発に使う組織にだけ当たる。有効化の policy が GuardDuty を止める間（security-tooling/ADR-0402 の「このリポジトリの運用（公式推奨からの逸脱）」）、detector は止める前と同じ ID で、状態が `DISABLED` のまま残る（2026-12-21 に、組織のすべてのアカウントの使うリージョンで読み取った）。止めた detector は finding を作らない。`DISABLED` の detector に書き出し先を作れるかは、GuardDuty の API Reference に書かれていない。そのため、決定1 の書き出しを次のように扱う。

1. 書き出し先の module は、`export.tf` の `guardduty_export_on`（bool の literal）が `true` のときだけ置く。止める間は `false` とする。`guardduty_export_on` が `true` なのは、`organization-baseline` の `guardduty_on` が `true` のときに限る。
2. log-archive の `writers.guardduty` の detector の ID は、止める間も変えない。
3. 止めるときは、security の workload root（書き出し先を消す）を先に、organization-baseline（policy を止める）を後に当てる。security を当てる前に、書き出しを有効にしたままの revision（止める変更を取り込む前の木）で決定5 の確かめを行い、使うリージョンの書き出し先が `PUBLISHING` で、配送の失敗が無いことを確かめる。
4. 戻すときは、organization-baseline（policy を有効にする）を先に、security の workload root（書き出し先を置く）を後に当てる。書き出し先を置いた後に、決定5 の確かめを行う。

保証すること: 書き出し先の module の数が `guardduty_export_on` の値と一致すること（`tests/export.tftest.hcl`）。`guardduty_export_on` が `true` なら `guardduty_on` も `true` であること（同）。security の mock の plan の書き出し先が、使うリージョンのすべてで0か、すべてでちょうど1つであること（`PLAN-GDW-01`）。止める間、使うリージョンのそれぞれに detector がちょうど1つ在り、状態が `DISABLED` であること（`make setup-organization-baseline-guardduty-member-check`）。

保証しないこと: detector の ID が止める前と同じであること（入口は ID を照らさない。読み取りで確かめた事実である。変わっていれば、audit-evidence の README の手順で `writers.guardduty.detectors` を直し、同じ変更で `conftest/plan/decl.json` の `guardduty_wiring.source_arns` も直して（`PLAN-GDW-02`）、log-archive の workload root を security の workload root より先に当てる）。止める前の確かめで保管庫への配送を確かめられなかった finding（確かめの時点で配送を待っていたものを含む）。
<!-- sample:end -->

## 見直し条件

- GuardDuty User Guide が Object Lock の既定の保持を持つ Bucket への書き出しを扱うようになったとき（案A を比べ直す）
- 受けの Bucket から保管庫への複製の形が変わるとき
- 使うリージョンを変えるとき
- 委任管理者を security のほかのアカウントへ移すとき
- 受けの Bucket の Bucket Policy が公式の例の形（audit-evidence/ADR-0102 決定2）でも書き出し先の作成が落ちるとき。比べ直しの手は audit-evidence/ADR-0102 の見直し条件が持つ
