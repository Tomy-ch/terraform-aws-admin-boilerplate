> このファイルは `audit-evidence.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# audit-evidence 手順書

## 1. 設定の概要

log-archive のアカウントの証跡の保管庫と Config の受けの Bucket（[`usecases/audit-evidence/README.md`](../../usecases/audit-evidence/README.md)）は、log-archive の workload root（`env/log-archive`）を CI が apply して作る。人が行うのは、Plan と Unit Test が見られない実 API の応答の確認と、受けの Bucket から保管庫への複製に失敗した版を運ぶ job（4）と、GuardDuty の複製の状態を持たない版を運ぶ job（5）の作成である。確認は、書き手（組織の trail と Config）が配信を始める前と後に1回ずつ行う。4 の job は複製の失敗の alarm が鳴ったときに、5 の job は複製のルールが無い間に届いた版や、finding のアカウントを外す前に複製の状態を持たない版が見つかったときに作る。

| 実施者 | 担当 |
| --- | --- |
| リポジトリの管理者 | 書き手の前と後の確認、結果の Pull Request への記録 |
| break-glass の資格情報を持つ人 | 複製に失敗した版を運ぶ job の作成（4）、複製の状態を持たない GuardDuty の版を運ぶ job の作成（5） |

前提:

- log-archive の workload root が apply されていること
- 手元の端末に、IAM Identity Center の `<project>-read-only` の permission set の profile が、管理アカウントと log-archive のアカウントの2つ在ること。管理アカウントの profile は [`organization-baseline.md`](organization-baseline.md) の 3.12 で作る。log-archive の profile は、`aws configure sso` を管理アカウントと同じ SSO の session で実行し、アカウントに log-archive、role に `<project>-read-only` を選んで作る
- この手順書の make の入口は、4 と 5 の job の作成を除いて読み取りだけである。どれも profile（`PROFILE`）を受け、region を log-archive の workload root の provider の region から読む

## 2. 書き手の前の確認

組織の trail（#473）と、各アカウントの Config の配信（#22。配信元は `env/log-archive/main.tf` の `config_source_envs`）を有効にする変更の前に行い、結果をその変更の着手の条件にする。

1. log-archive の profile で、保管庫を確かめる。入口は次を1行ずつ `✅`・`❌` で出す
   - Object Lock が有効で、既定の保持が COMPLIANCE・`env/log-archive/main.tf` の `retention_days` の日数であること
   - Bucket Policy の文の Sid と Effect が、`usecases/audit-evidence/internal/archive-bucket/policy.tf` の文（TLS と削除と保持の Deny、Config の受けの Bucket から届く prefix の外への複製の Deny、CloudTrail の Allow と、`env/log-archive/main.tf` の module が `audit_reader_account_id` に12桁の ID のリテラルか `local.account_ids["<env>"]` を渡すときだけ security の調査用の role の読み取りの Allow）とちょうど一致すること。`audit_reader_account_id` が無いかリテラルの `null` なら読み取りの文を期待せず、ほかの式（実行時に `null` になりうる条件式など）なら確認を始めずに止まる。Config の文は保管庫に無い。文の Action・Principal・Condition は見ない（plan の Policy Test が見る）
   - 配信の途絶の alarm がただ1つで ALARM（書き手の配信の前なので）、ALARM・OK・INSUFFICIENT_DATA の通知先がどれも ops-notification の Topic だけであること。apply の直後は、最初の評価（1時間）まで INSUFFICIENT_DATA でありうるので、そのときは時間を置いて実行し直す
   - アクセスログの delivery がただ1つで、Log Group へ送ること
   - `env/log-archive/main.tf` の `config_source_envs` が空でなければ、Config の受けの Bucket（`<project>-log-archive-audit-cfg-<アカウント ID>-<region>-an`）について次も出す（空なら受けの Bucket を読まない）
     - Object Lock が有効でないこと（Config は Object Lock の既定の保持を持つ Bucket へ配信できない。[audit-evidence/ADR-0106](../../usecases/audit-evidence/docs/adr/0106-config-landing-bucket-and-replication.md)）
     - Bucket Policy の文の Sid と Effect が `usecases/audit-evidence/internal/landing/policy.tf` の文と一致し、Config の配信元ごとの文（`AWSConfigBucketDelivery<アカウント ID>`）が `config_source_envs` の数だけ在ること
     - 複製のルールがただ1つの `config-to-vault` で、Enabled で、送り先が保管庫であること
     - 複製の失敗と滞りの alarm（`<project>-log-archive-audit-cfg-replication-failed`・`-delayed`）がそれぞれただ1つで、3つの通知先がどれも ops-notification の Topic だけであること。状態は見ない（複製が無い間は metrics が出ない）
   - `env/log-archive/main.tf` の `audit_evidence_writers` が `guardduty` を持てば、GuardDuty の受けの Bucket（`<project>-log-archive-audit-gd-<アカウント ID>-<region>-an`）について、行の頭に `GuardDuty の` を付けて次も出す（持たなければ、確かめていないと1行出す）
     - Object Lock が有効でないこと
     - Bucket Policy の文の Sid と Effect が、`usecases/audit-evidence/internal/landing/policy.tf` の TLS・書き込み・削除の Deny、folder を書く role の Deny、GuardDuty の文とちょうど一致すること
     - 複製のルールが、管理アカウントが共有するアカウントの ID の一覧と管理アカウントから、`env/log-archive/main.tf` の `guardduty_retired_envs` の env を除いたアカウント（finding のアカウント）ごとの `guardduty-to-vault-<アカウント>` とちょうど一致し、どれも Enabled で、送り先が保管庫であること。`guardduty_retired_envs` が委任管理者の env か、一覧に無い env を含めば、受けの Bucket を読む前に 1 で止まる
     - finding のアカウントごとの複製の失敗と滞りの alarm（`<project>-log-archive-audit-gd-replication-<アカウント>-failed`・`-delayed`）が、Config の受けの Bucket と同じ形であること
     - 受けの Bucket の `AWSLogs/` の直下のアカウントの prefix が、どれも Enabled で保管庫へ送る複製のルールに運ばれること（ルールの無いアカウントの finding は、保管庫に入らないまま受けの Bucket の失効で消えうる。この件数から、既に消えた版は分からない）。`guardduty_retired_envs` の env のアカウントの prefix は数えず、その件数を別の行に出す（6 の手順1 が版を照らしている）
     - `guardduty` の `detectors` のリージョンごとに、folder（`AWSLogs/<委任管理者のアカウント>/GuardDuty/<リージョン>/`）が 0 byte で在ること。委任管理者のアカウントは、`account_id` が引く env を、管理アカウントが共有するアカウントの ID の一覧で引く（組織の読み取りと、その一覧の読み取りを使う）

   ```sh
   make setup-audit-evidence-vault-check PROFILE=<log-archive の read-only の profile>
   ```

2. 管理アカウントの profile で、証跡の鍵の `DescribeKey` を確かめる。資格情報が組織の管理アカウントのものでなければ確かめずに止まる。組織の `<project>-log-archive` のアカウントの鍵を、alias の ARN で引けば通り、key の ARN で引けば `AccessDeniedException` で拒まれること（Key Policy の `kms:RequestAlias`。[audit-evidence/ADR-0201](../../usecases/audit-evidence/docs/adr/0201-archive-key-cross-account-services.md)）を出す。拒否が Key Policy によるものか IAM によるものかは区別しない（alias の ARN で通るので、IAM が `kms:DescribeKey` を許していることは確かめている）

   ```sh
   make setup-audit-evidence-describe-key-check PROFILE=<管理アカウントの read-only の profile>
   ```

どちらも、すべて `✅` なら 0、`❌` が在るか資格情報が前提に合わなければ 1、aws の失敗、読めない応答、Terraform の宣言を読めないときは 2 で終わる。出力の12桁の数字は伏せる。結果は `✅`・`❌` の行を、書き手を有効にする Pull Request に写す。aws の失敗の行は、aws のエラーの文が SSO のセッション名（利用者の名前）を含みうるので写さず、Pull Request には失敗した操作の名前だけを書く。

## 3. 書き手の後の確認

組織の trail（#473）を有効にする変更を security へ昇格する apply の後、trail の最初の object が保管庫に届いてから行う（届くまで数分から十数分かかる）。Config の配信元が在れば、配信元のそれぞれの Config の最初の object も受けの Bucket に届いていること。log-archive の profile で、入口は次を1行ずつ `✅`・`❌` で出す。

- 組織の trail が配信した object が、`AWSLogs/<組織の ID>/` の下に在ること（key の辞書順で最初の1つを読む）。無ければ `❌` で、object の保持の行は出さない。届いていないなら時間を置いて実行し直す
- その object に保持が付き、mode が COMPLIANCE で、期限が object の作成から `env/log-archive/main.tf` の `retention_days` の日数（差が1時間未満）であること
- `env/log-archive/main.tf` の `config_source_envs` が空なら、Config の配信を確かめていないことを、`✅` でない行で出す。成否は組織の trail と alarm の行で決まる
- `config_source_envs` が空でなければ、宣言の配信元と、Config の受けの Bucket の Bucket Policy の配信の文の配信元が、アカウントの集合でも文の数でも一致すること。env からアカウントへは、管理アカウントが組織へ共有するアカウントの ID の parameter と、管理アカウントの ID で解く。配信の文として数えるのは、Sid が `AWSConfigBucketDelivery` で始まる文と、Sid に依らず object の書き込み（`s3:PutObject` に当たる Action）を許す文である。数えた文のそれぞれに、Sid の末尾・`Resource`・`aws:SourceAccount` が同じアカウントで、`Effect` が Allow、principal が Config の service だけ、Action が `s3:PutObject` だけであることを求める。合わなければ `❌` で、配信元ごとの行は出さない。配信の文が無い配信元は env の名前で、宣言に無いアカウントの文と形の違う文は件数で出す
- 配信元の env ごとに、受けの Bucket の `AWSLogs/<そのアカウント>/Config/` の下に、Config が配信した object（key が region・年・月・日の段の下の、`ConfigHistory` か `ConfigSnapshot` の段のファイル）が在ること。region の段をすべてたどり、最初に見つけた1つを読む。Config が書き込みの確かめに置くファイルは数えない。無ければ `❌` で、その env の残りの行は出さず、ほかの env は続ける。Config の履歴は6時間ごとに、変更の在った resource の型にだけ届くので、届いていないなら時間を置いて実行し直す
- その object について、保管庫の同じ key に replica が在り、保持が付き、mode が COMPLIANCE で、期限が受けの Bucket での作成から `retention_days` の日数以上（1時間未満の不足は許す）であること。replica が無ければ、複製が済むまで時間を置いて実行し直す（多くは15分以内）。保持の起点が受けの Bucket での作成から何分後かを、確認の行ではなく記録の行として出す（[audit-evidence/ADR-0106](../../usecases/audit-evidence/docs/adr/0106-config-landing-bucket-and-replication.md) の検証方法）
- 同じく `config_source_envs` が空でなければ、複製の失敗と滞りの alarm（`<project>-log-archive-audit-cfg-replication-failed`・`-delayed`）がそれぞれただ1つで、状態が ALARM でないこと。alarm は欠けた data を前の状態のまま読み、複製の失敗が無い間は失敗の metrics が出ないので、INSUFFICIENT_DATA も通す。この行が見るのは、いま ALARM でないことだけである。INSUFFICIENT_DATA は、失敗が無いことと metrics が出ていないことを区別しない（metrics が出ることは「mock では検出できない故障モード」として [usecases/audit-evidence/README.md](../../usecases/audit-evidence/README.md) が挙げる）。ALARM の後に OK へ戻っても `FAILED` の版は残るので（4節）、過去の失敗が無いことも見ない。replica の行は配信元ごとに object を1つ読むだけなので、ほかの object の複製の失敗が ALARM のまま残っていれば、この行で見つかる
- 配信の途絶の alarm がただ1つで OK であり、ALARM・OK・INSUFFICIENT_DATA の通知先がどれも ops-notification の Topic だけであること。alarm は1時間ごとに評価するので、最初の配信から1時間の評価を経るまでは ALARM のままでありうる。そのときは時間を置いて実行し直す

```sh
make setup-audit-evidence-writer-check PROFILE=<log-archive の read-only の profile>
```

`SINCE` を渡さなければ、Config の行は object が在ることだけを見て、いつの配信かは見ない（行にそう出す）。配信元を足した後や、policy を広げた後の配信を確かめるときは、その時刻を UTC で渡す。Config の行は、`LastModified` がその時刻以後の object を求める。読むのは、key の日の段が `SINCE` の UTC の日の前日以後の object だけである。組織の trail の行は変わらない。宣言の配信元が0件なら、`SINCE` は使わない。

```sh
make setup-audit-evidence-writer-check PROFILE=<log-archive の read-only の profile> SINCE=2026-12-07T15:00:00Z
```

行に出るのは、env の名前・件数・渡した `SINCE` の時刻・保持の日数と起点の差で、アカウントの ID・object の key・Bucket の名前は出ない。aws の失敗の行は、error code と操作の名前だけである。宣言の配信元が在り、対応表を読めたときは、資格情報のアカウントが対応表の log-archive でなければ、受けの Bucket を読む前に 1 で止まる。別のアカウントの資格情報では、多くはその前に、保管庫が見つからず 2 で止まる。この入口が保証しないことは次のとおりである。

- 配信元ごとに読む object は1つである。region ごとの配信と、その後も配信が続いていることは見ない
- 配信の文の、`aws:SourceAccount` のほかの条件（`s3:x-amz-acl`）は見ない。受けの Bucket の配信元ごとでない文も見ない（書き手の前の確認が Sid と Effect を見る。文の全体は、宣言の側を `usecases/audit-evidence/internal/landing/tests/` の Unit Test が固定する）
- key の日の段が `SINCE` の前日より古い object は、`LastModified` が `SINCE` 以後でも数えない
- 宣言の配信元が0件のときは、受けの Bucket と Bucket Policy が残っていても読まない
- 別の組織に同じ名前の環境が在る場合は見分けない

終了コード、12桁の数字の伏せ、結果の写し方は2節と同じである。結果は組織の trail を有効にした issue に写し、Config の配信元ごとの行と保持の起点の行は Config の配信を有効にした issue（#22）にも写す。

## 4. 複製に失敗した版を保管庫へ運ぶ

複製の失敗の alarm（`<project>-log-archive-audit-cfg-replication-failed`）が ALARM を知らせたときに行う。複製の状態が `FAILED` の版は自動では再送されず、受けの Bucket の lifecycle も失効させないので、job を作るまで受けの Bucket に残る。alarm が OK に戻っても `FAILED` の版が無くなったことにはならない（[audit-evidence/ADR-0106](../../usecases/audit-evidence/docs/adr/0106-config-landing-bucket-and-replication.md) 決定7・8）。

job を作るには、log-archive のアカウントで `s3:CreateJob` と、Batch Replication の role（`<project>-log-archive-audit-cfg-batch-replication`）への `iam:PassRole` が要る。メンバーアカウントへ入る Identity Center の permission set はこれを持たないので、log-archive の break-glass の role のセッションの profile を使う。SCP の `protect-log-vault` は、この2つを拒まない（複製のルールの role への `iam:PassRole` だけを拒む）。

1. 失敗の原因（鍵の Key Policy、複製の role の権限、保管庫の Bucket Policy の Deny など）を直す変更が昇格していることを確かめる。原因が残ったまま作った job は、同じ版でまた失敗する
2. log-archive の break-glass の role の profile で job を作る。profile は [`organization-baseline.md`](organization-baseline.md) の 3.10 の手順4 の形で置く。入口は、受けの Bucket の名前が資格情報のアカウント ID を持つので、その複製のルールが保管庫へ送る形で読めることと Batch Replication の role が在ることを確かめてから、作る job を示し、project の名前の打ち込みを受けて作り、job の ID と状態を出す。`FAILED` の版が在るかは読まないので、alarm が鳴っていないときは実行しない

   ```sh
   make setup-audit-evidence-config-replication-retry PROFILE=<log-archive の break-glass の role の profile>
   ```

   job は、複製の状態が `FAILED` の版を対象に S3 が生成した manifest で、複製のルールに従って版を運ぶ（`S3ReplicateObject`）。manifest と完了の report は保存しない。確認を待たずに始まる
3. log-archive の read-only の profile で、この入口が作った90日以内の最新の job が `Complete` で、失敗した task が無く、task が1件以上在る（運んだ版が在る）ことを確かめる。job は、複製のルールの ID と受けの Bucket の名前を含む Description で見分け、Description が受けの Bucket の名前を含まない job は数えない。そのような job は、作ったときに出した job の ID で読む。`Complete` になるまでは時間を置いて実行し直す。task の全数・成功・失敗の件数も出す

   ```sh
   make setup-audit-evidence-config-replication-retry-check PROFILE=<log-archive の read-only の profile>
   ```

4. 作った日と job の ID、3 の `✅`・`❌` の行と件数を issue か Pull Request に記録する。break-glass の使用として、[`organization-baseline.md`](organization-baseline.md) の 3.6 の手順5 の出力と一緒に残す

job は完了の report を保存しないので、版ごとの失敗の理由は残らない。失敗した task が在れば、原因を CloudTrail と複製の metrics から探し、直してから 2 からやり直す。job の ID の12桁の数字の並びは出力で伏せられうる。

GuardDuty の受けの Bucket の複製の失敗（alarm `<project>-log-archive-audit-gd-replication-<アカウント>-failed`）も、同じ手順で行う。Batch Replication の role は `<project>-log-archive-audit-gd-batch-replication`、複製のルールは finding のアカウント（`guardduty_retired_envs` の env を除く）ごとの `guardduty-to-vault-<アカウント>` で、入口は次の2つである。

```sh
make setup-audit-evidence-guardduty-replication-retry PROFILE=<log-archive の break-glass の role の profile>
make setup-audit-evidence-guardduty-replication-retry-check PROFILE=<log-archive の read-only の profile>
```

## 5. 複製のルールが無い間に届いた GuardDuty の版を保管庫へ運ぶ

GuardDuty の受けの Bucket に、その prefix を運ぶ複製のルールが無い間に届いた finding の版は、複製の状態を持たない。複製の状態が `PENDING`・`FAILED` の版と違い、受けの Bucket の lifecycle の失効・削除が保留されないので、運ぶ前に消えうる（[audit-evidence/ADR-0106](../../usecases/audit-evidence/docs/adr/0106-config-landing-bucket-and-replication.md) 決定5・8）。2 の確認がルールの無い prefix を数えたとき、そのアカウントのルールを足す変更を log-archive に昇格してから行う。権限と profile は 4 と同じである。

1. そのアカウントの複製のルールを足す変更が log-archive に昇格していることを、2 の確認（ルールの無い prefix が0件）で確かめる。ルールに当たらない版は、job の manifest に入らない
2. log-archive の break-glass の role の profile で job を作る。入口は、資格情報が log-archive の `<project>-break-glass` の role のセッションであることと、4 の 2 と同じ確かめの後、finding のアカウントごとの複製のルールの prefix（`AWSLogs/<アカウント>/GuardDuty/`）の下の版を、0 byte の版（委任管理者の folder を含む）も含め、現行・非現行ともに終わりまで列挙し、版ごとに key（アカウントは env に替える）・version ID・現行か非現行か・大きさ・複製の状態を出す。delete marker と、どのルールの prefix にも当たらない key（ちょうど `AWSLogs/` や、外した env のアカウントの prefix）は列挙しない。列挙か状態の読み取りが落ちるか、複製の状態を持たない版（候補）が無ければ、job を作らずに終わる。候補が在れば、作る job を示し、project の名前の打ち込みを受けて、候補の key と version ID を `tmp/setup/<受けの Bucket の名前>-backfill-candidates.json` に残してから作る。残せなければ job を作らない

   ```sh
   make setup-audit-evidence-guardduty-replication-backfill PROFILE=<log-archive の break-glass の role の profile>
   ```

   job は、複製の状態を持たない版（`NONE`）を対象に S3 が生成した manifest で、複製のルールに従って版を運ぶ。FAILED の版の再試行（4）の job とは Description で分ける
3. 2 と同じ checkout で、log-archive の read-only の profile で確かめる。2 で残した記録と同じ起動の job（Description に起動の識別子を持つ）が `Complete` で失敗した task が無く成功した task が在ることと、2 で残した候補の key と version ID の組ごとに、受けの Bucket のその版の複製の状態が `COMPLETED` で、保管庫の同じ key と version ID の版が replica で Object Lock の保持を持つことを確かめる。版を読めない組を含め、確かめられなかった組を `❌` の行で出し、その件数も出す。組ごとの mode と期限も出す

   ```sh
   make setup-audit-evidence-guardduty-replication-backfill-check PROFILE=<log-archive の read-only の profile>
   ```

4. 2 で出した版の一覧と、3 の `✅`・`❌` の行を issue か Pull Request に記録する。2 の一覧の複製の状態が `NONE` の行が候補で、3 はその組ごとに1組の `✅`・`❌` を出す。0 byte の版も、現行・非現行を問わずほかの版と同じく1組として照らす。非現行の版の結果は、2 で非現行だった版の key と version ID の行を使う。2 の前に消えた版は、どちらの入口にも出ない。消えたことが分かった版は、その旨を記録する

## 6. GuardDuty の finding のアカウントを外す

GuardDuty の finding の所属アカウントから env を外すとき（[deployment-identity/ADR-0201](../../usecases/deployment-identity/docs/adr/0201-enumerated-permissions.md) 決定15）、log-archive の2つの root の `guardduty_retired_envs` に、workload root（`env/log-archive/main.tf`）、identity root（`env/log-archive/identity/main.tf`）の順に env を足す。identity root の一覧は workload root の一覧の部分集合でなければならず、委任管理者の env（security）はどちらにも置けない（`make root-check` の `RT303`）。この一覧は、稼働中のメンバーの監査を止める入口でも、組織からアカウントを外す入口でもない。

外す env のアカウントの prefix の下に、複製の状態を持たない版（0 byte の版を含む）が在るときは、外す前に、`setup-audit-evidence-guardduty-retire-drain-check`、`setup-audit-evidence-guardduty-replication-backfill`、`setup-audit-evidence-guardduty-replication-backfill-check`、`setup-audit-evidence-guardduty-retire-drain-check`（同じ `ENV`）の順に回収して照らす。2つ目と3つ目は 5 の手順2・3 で、外す env の複製のルールが在る間に行う。3つ目は、2つ目がこの回の job を作ったときだけ行う（2つ目が候補0件で job を作らずに終わったときに3つ目を行うと、同じ checkout に残る前の回の記録を照らす）。2つ目が候補0件で終わり、1つ目で状態を持たなかった版が見えなくなっていれば、その版は回収を確かめられなかったものとして記録する。3つ目の結果は全部の候補について残し、外す env のアカウントの prefix の候補に確かめられなかったものが在れば、最後の確認の結果にかかわらず次へ進めない。

管理アカウントが共有するアカウントの ID の一覧の、外す env とその ID の対応は、手順4 の昇格が済むまで同じ値で残す。キーを消すことも、同じ env に別の ID を割り当てることも、両方の root が旧 ID の構成物と権限を引けなくする（どちらの root も、`guardduty_retired_envs` の env が一覧に無ければ plan で止まる）。

1. 外す env が今後 finding の配送元にならないことを確かめてから、log-archive の read-only の profile で、受けの Bucket のその env のアカウントの prefix（`AWSLogs/<アカウント>/GuardDuty/`）の下の現行・非現行の版を、0 byte の版も含めて終わりまで読み、どの版も複製の状態が `COMPLETED` で、保管庫に同じ key と version ID の replica が、保管庫の既定の保持の mode（`COMPLIANCE`）と、最後の保管庫の読み取りの後に読んだ時刻より後の期限を持つことを確かめる。照らせない版は、版ごとの行と、状態ごと（`PENDING`・`FAILED`・状態なし・ほかの状態・replica を照らせない）の件数で出す。`PENDING` は時間を置いて実行し直し、`FAILED` は 4 の GuardDuty の入口で、状態なしは 5 で運んでから実行し直す。`✅` になるまで次へ進めない

   ```sh
   make setup-audit-evidence-guardduty-retire-drain-check PROFILE=<log-archive の read-only の profile> ENV=<外す env>
   ```

2. `env/log-archive/main.tf` の `guardduty_retired_envs` に env を足し、`conftest/plan/decl.json` の `audit_evidence_guardduty_findings.shared.retired_envs` の `log-archive-workload` を同じ値にする変更を、log-archive へ昇格する（2つが同じ値であることは `env/log-archive/tests/` の Unit Test が見る）。workload root の複製のルール・複製の role の宛先・保管庫と鍵の許可・その env の2つの alarm が消える。identity root と共有の一覧は変えないので、plan の refresh と apply の削除と、失敗した後の実行し直しに旧 ID の権限が残る
3. 昇格の apply の後、log-archive の read-only の profile で、その env の複製の失敗と滞りの alarm（`<project>-log-archive-audit-gd-replication-<アカウント>-failed`・`-delayed` の2つの完全な名前）が無く、残す finding のアカウントの複製のルールと alarm が `guardduty_retired_envs` を除いた対応表とちょうど一致することを確かめる。alarm は名前の接頭辞（`<project>-log-archive-audit-gd-replication-`）で metric・composite・log の3つの種類ともすべて読み、外した env の2つの名前がどの種類にも無いことと、前に外した env の alarm と metric でない alarm を含むほかの alarm が無いことと、各 alarm がそのアカウントのルールの複製の metric（`AWS/S3` の `RuleId`・`SourceBucket`・`DestinationBucket`）を見ることも見る。あわせて、受けの Bucket の `AWSLogs/` の下の prefix が外した env のほかはどれも複製のルールに運ばれることを確かめる。`guardduty_retired_envs` に env が無ければ確かめずに 1 で止まる。結果の行は、外した env、適用した revision と一緒に昇格の Pull Request に記録する。`✅` になるまで次へ進めない

   ```sh
   make setup-audit-evidence-guardduty-retire-removal-check PROFILE=<log-archive の read-only の profile> ENV=<外した env>
   ```

4. 別の変更で、`env/log-archive/identity/main.tf` の `guardduty_retired_envs` に同じ env を足し、log-archive の identity root へ昇格する。ここで初めて、deployment-identity が組む GuardDuty 用の boundary の、保管庫の旧 ID の prefix（`AWSLogs/<アカウント>/GuardDuty/*`）が消える

GuardDuty の finding の所属アカウントの集合は、委任管理者を含めて16件までである（deployment-identity の `audit_evidence_sources.guardduty_finding_account_ids`）。件数は identity root の集合で数えるので、手順2・3 の後も手順4 の昇格が済むまでは、外す env の ID も1件に数える。集合が16件のときに新しい finding のアカウントを足すのは、外す env の手順4 の昇格が済んだ後にする。手順4 より前に足すと、identity root の集合が17件になり plan で止まる。17件以上を要するときは、boundary と audit-evidence の policy の長さの見直しが要る（deployment-identity/ADR-0201 決定21）。

外した env を finding のアカウントへ戻すときは逆の順にする。先に identity root の `guardduty_retired_envs` から env を消して昇格し、その後で workload root の一覧と `conftest/plan/decl.json` の値から消して昇格する。両方の一覧から消えた後でなければ、共有の一覧の対応を変えない。
