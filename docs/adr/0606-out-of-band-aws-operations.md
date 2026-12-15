# ADR-0606: Terraform の外の AWS の書き込みを、承認した manifest だけで行い、記録する

- Status: Proposed
- Date: 2026-12-15
- Scope: repository-wide
- Related: ADR-0101, ADR-0204, ADR-0301, ADR-0401, ADR-0501, ADR-0504, ADR-0601, ADR-0602, ADR-0604, ADR-0701, ADR-0702, state-backend/ADR-0104, audit-evidence/ADR-0102

## Context

インフラの正となる状態は、Git の Terraform の宣言である（ADR-0601 決定1）。それでも、AWS の API を直接呼ぶほかない書き込みが残る。

- Terraform が作らない資源（AWS が作る既定の VPC）
- state から外した資源の後始末（鍵の削除の予約、Topic の削除）
- 一回限りの操作（backfill の job の起動）
- CI の role では行えない回復（ADR-0602 決定9）

いまは、`scripts/setup` の書き込みの入口（ADR-0702 決定26・27）と、人の手元の shell の2つで行っている。

手元の shell の作業は、誰が・どの承認で・何を打ち・AWS が何を返したかを残さない。手作業の37本を読んで分類した。shell の分岐・ループ・jq・待ちを持たずに1行1命令で書けるのは8本で、AWS の書き込みは0本だった。分岐と値の受け渡しは、実行の前に展開しなければ、承認の対象を固定できない。

`scripts/setup` の入口は、規律（前提の読み取り・差分・人の確認・閉じた書き込みの一覧・読み直し）を持つ。一方で、承認の記録と、行ごとの結果と、AWS の側の証跡との照合を持たない。

AWS CLI は、shell を通さなくても、引数と環境から任意の解釈を受ける。

- option の名前の省略と重複
- `--name=value`
- `--cli-input-json`
- 値の `file://`
- alias の `!` の shell
- 設定の `credential_process`

`--debug` の stderr は、要求 ID と一緒に session token を出す。

保証は、実行する主体の権限で決まる。break-glass の role は `AdministratorAccess` を持つ（ADR-0301 決定19）。その主体は、どの機構も通らずに要求できる。

## Decision

### 範囲

1. Terraform の宣言の外の AWS の書き込みは、`ops-migrate`（運用機構。ADR-0702 決定1）の plan と apply で行う。対象は、どの root の宣言にも無い資源と、`removed` で state から外した資源に限る。
   - 移行のファイルは、対象が宣言の外である根拠を必須の欄に持つ（state から外した Pull Request、または Terraform が作らない理由）。
   - Terraform の宣言で持てる資源の変更と、drift の解消（ADR-0601 決定13）に使わない。
2. 実環境テストの検証と掃除（ADR-0401 決定14、ADR-0702 決定26 の driver）と、`scripts/setup` の入口（ADR-0702 決定26・27）は、この ADR の対象外とする。`scripts/setup` の書き込みの入口をこの機構へ移すときは、入口ごとにこの ADR と ADR-0702 を改める。

### plan と manifest

3. plan は読み取りだけを行い、承認の単位である manifest を作る。
   - manifest の行は、型付きの操作と、その操作から機構が一通りに生成した argv（表示と照合の形）の組とする。
   - 分岐・ループ・値の受け渡しは、plan の planner（機構の Go の閉じた一覧）が展開する。
   - plan の時点で確定できない先（AWS が返す識別子、次の分岐、待ちの後の状態）は、その manifest に含めない。待ちは manifest の境界とし、待ちの後の作業は次の plan で作る。
4. manifest は、型と配列の境界を保つ、鍵の順と空白を固定した JSON とし、承認の対象をその SHA-256 とする。manifest は次を含む。
   - 一回限りの実行 ID
   - リポジトリと commit
   - 移行のファイルの path と blob
   - env・account・partition・region
   - 期待する role の ARN
   - 機構の binary の digest
   - 制御ファイルの digest
   - 作成と失効の時刻
   - 行
   資格情報を含めない。
5. 各行は、前提（書き込みの直前に読み直す読み取りの条件）と、再開の型（決定14）と、公開してよい要約（`scripts/lib/publicdiag` の文法に合うもの）を持つ。

### 実行

6. apply は、承認した digest の manifest だけを実行する。
   - 行ごとに、型付きの操作から argv を生成し直し、manifest の argv との完全一致を確かめる。
   - 制御ファイルの照合をやり直す。
   - 書き込みの直前に、その行の前提を読み直す。前提が崩れていれば、行を増減せず止める。
   - 失効の時刻は、各書き込みの直前に評価する。
7. AWS の呼び出しは Go SDK で行う。機構は外部のプログラムを起動しない。
   - SDK は、機構が組んだ設定だけを使う：資格情報、region、再試行とページングの回数を機構が数える設定。
   - 共有の設定ファイルと credentials のファイルと、`credential_process` を読まない。
   - 資格情報を受ける段（決定19）だけは、人の設定を読む。
   - SDK の依存は `scripts/go.mod` で固定し、ADR-0501 決定3 と ADR-0702 決定8・9 の検討を経る。
8. 再試行とページングによって、1つの行は複数の AWS の要求になりうる。機構は、行ごとの要求を数えて記録する。

### 制御ファイル

9. 各行の生成した argv を、制御ファイルのルールに照らす。
   - 制御ファイルは JSON で、ルールの並びを持つ。
   - 上から照らし、最初に当たった終端のルールで決める。どの終端のルールにも当たらない行は拒否する。
   - アクション
     - 終端：`allow`、`deny`、`approve`（許すが、行ごとの追加の確認を要する）
     - 非終端：`count`（当たったことを記録して次のルールへ進む）
   - 既定は `deny` で、変えられない。
10. ルールの項目
    - 必須
      - `id`：英小文字・数字・ハイフンで、重複しない
      - `match`：argv の要素の並び
      - `action`
      - `reason`：空白だけでない文字列
    - 任意
      - `phase`：`plan` か `apply`。省けば `plan` だけに効く
      - `env`：空でない env の名前の配列
      - `expires`：UTC の瞬間。その瞬間を含まない
    - `match` の要素：literal、`re:` で始まる要素（Go の regexp で要素の全体に当てる）、`*`（ちょうど1要素）、`**`（0個以上。`deny` と `count` だけ）。
    - `allow` と `approve` は argv の全体に一致する。
    - 先頭の2要素（サービスと操作）は literal とする（`deny` の `re:` を除く）。
    - 書き込みを許すルールは `phase: apply` を明示する。`plan` の段で許すのは、読み取りの閉じた一覧の操作だけとする。
11. 制御ファイルより前に、機構の Go が持つ組み込みの拒否を当てる。制御ファイルで上書きできない。
    - 引数の外への道
      - `--cli-input-json`・`--cli-input-yaml`
      - 値の `file://`・`fileb://`・`http://`・`https://`
      - endpoint・profile・debug・CA・署名の省略の option
      - そのほかのグローバルの option
    - AWS の中で任意の実行か権限の昇格になる操作（一覧は機構の Go が持つ）
    - ASCII でない文字・制御文字・NUL を含む値（型で名指して許すものを除く）
    - 一覧の変更は、機構の Go と、この ADR の変更として行う。

### 承認と保証

12. CI の経路
    - 用途の role と、required reviewer を持つ GitHub の environment `<env>-ops` で実行する。
    - apply は、plan の artifact の digest・起動の入力の digest・記録の digest の3つの一致と、実行 ID が未使用であることを確かめてから実行する。
    - `approve` の行を含む manifest は、environment `<env>-ops-approve` で、その行の digest を入力に含めて再確認を受ける。
    - 用途の role の権限は、許可リストの操作の和に限り、決定11 の組み込みの拒否の操作を含めない。記録先・その鍵・trail・role 自身の権限を変える権限を持たない。
13. 保証は、実行の場所で分ける。
    - CI の経路は、承認した manifest の行だけが、その role で実行されることを保証する。
    - 手元の経路（決定19）は、その保証を持たない。独立した証跡（CloudTrail）の照合（決定17）で、承認行の無い要求を検出し、説明できることを保証する。
    - 真の境界は IAM の権限であり、機構と制御ファイルは、監査と誤操作の防止の層である。
14. 行ごとの実行の順
    1. 意図を記録する。記録できなければ送らない。
    2. AWS へ送る。
    3. 結果を別の object として追記する。
    - 送った後に応答か記録を失った行は「結果不明」とし、後続を止める。
    - 再開は、planner が操作ごとに宣言した型で行う。
      - `token`：承認の時に固定した冪等のトークンで、同じ要求を送り直す
      - `postcondition`：事後の状態から達成を一意に判定できるとき、読み取りで達成を確かめて記録する
      - `replan`：自動では送り直さず、残りを再計画・再承認する
    - AWS がエラーを返した行で、その manifest は終わる。
15. 所有者1人の運用では、`approve` の追加の確認は二者承認ではない。「本人による再確認」として、対象・影響・その行の digest に結び付けて記録する。

### 記録と照合

16. 記録は、log-archive のアカウントの専用の証跡の Bucket に置く。その Bucket は、新しいユースケース `ops-ledger` が持つ。
    - Object Lock の COMPLIANCE と版を持つ。
    - 書き込みは `If-None-Match: *` を Bucket Policy で強制する。
    - 記録は版 ID を添えて読み、最新版だけを読まない。key の衝突を成功とみなさず、既存の内容を照らす。
    - state Bucket と、audit-evidence の保管庫には置かない。
17. 照合（verify）は、CloudTrail の管理 event を、主体の session と時刻の窓で引き、両方向で行う。
    - 承認行に対応する要求
    - AWS にあって承認行の無い要求
    状態は、一致・要求 ID の欠け・照合待ち（配信の前）・候補が複数・承認行の無い要求に分ける。時刻の近さだけで一致と決めない。記録の Put（S3 の data event）の照合は、この ADR の対象外とする。
18. 公開の出力（job の要約、Pull Request）には、各行の公開してよい要約と、照合の状態の数だけを出す。argv の全体・AWS のエラーの文・応答は、証跡の Bucket にだけ置く。

### 手元の経路

19. 手元の経路は、ADR-0602 決定9 の回復と、CI の role では SCP に拒まれる作業に限る。
    - 資格情報は2つの段に分ける。1つ目の起動が人の profile から短命の資格情報を得る。2つ目の起動が、人の設定を読まずに、承認した manifest を実行する。
    - 標準入力が端末でなければ書かない（ADR-0702 決定27 と同じ）。
    - `approve` の行の直前に、その行の digest の先頭と project の名前の打ち込みを求める。
    - 記録と照合は CI の経路と同じとする。
20. エージェントは、この機構の plan と apply を起動しない（AGENTS.md のトリップワイヤ8 と同じ理由。plan も実環境を読む）。

## 検討した代替案

### 案A: 生の AWS CLI の argv を、shell を通さず実行する

手作業の AWS の書き込みは、1行1命令にそのまま載らなかった（0本）。CLI は、省略・重複・入力ファイル・alias・`credential_process` を解釈し、同じ要求を別の字面で書ける。`--debug` 以外で要求 ID を出さず、`--debug` は session token を出す。採らない。

### 案B: 型付きの操作から CLI の argv を生成し、apply で生成し直して一致を確かめる

argv を人が読める形のまま実行できる。それでも、CLI の子のプロセスの環境（HOME・設定・環境変数）を塞ぐ検証と、要求 ID を取れない問題が残る。SDK を正本にして、argv は表示と照合の形にする方を採る。

### 案C: 記録を state Bucket の別の接頭辞に置く

state Bucket は role ごとの key だけの書き込みを許し（state-backend/ADR-0104）、Object Lock を採らない（state-backend/ADR-0102）。`If-None-Match` は delete marker の後に通る。state の復旧と証跡の保全を、同じ Bucket で別々に検証できない。採らない。

### 案D: DynamoDB と Lambda

承認は GitHub か人の起動に頼るので、監査性を足さない。排他の道具を、S3 の lock file（ADR-0604 決定8）と二重にする。権限を持つ主体が常に在る。採らない。

### 案E: 作らずに、`scripts/setup` の入口を足し続ける

規律は保てるが、承認の記録・行ごとの結果・AWS の側の照合を持たない。採らない（入口そのものは決定2 のとおり残す）。

### 案F: 引数の外への道と任意の実行の API を、制御ファイルの既定の deny にする

上に `allow` を1行書けば外れる。それを落とす検査が要り、同じ一覧を宣言で二重に持つことになる。採らない。

### 案G: `approve` を二者承認とする

所有者1人では、同じ人が承認を2回押すだけになる。名前を二者承認にしても、判断の主体は1人である。採らない。

### 評価

| 評価軸 | 案A | 案C | 案D | 案E | 採用案 |
| --- | --- | --- | --- | --- | --- |
| Security | 低（CLI の解釈で迂回できる） | 中（state Bucket の拒否を緩める） | 中（常駐の主体） | 中（承認の記録が無い） | 高（SDK・組み込みの拒否・専用の role・COMPLIANCE） |
| Testability | 低 | 中 | 低 | 中 | 高（芯は AWS 無しでテストでき、採用の試験を sandbox で行う） |
| Contract Clarity | 低 | 中 | 中 | 中 | 高（manifest の digest が承認の対象） |
| Maintainability | 中 | 中 | 低 | 中（入口ごとに Go） | 中（planner と操作ごとに Go） |
| Scope Control | 低 | 中 | 低 | 高 | 高（対象を宣言の外に限る） |

評価軸の定義は repository-wide/ADR-0101 を参照する。

## 意図的に捨てるもの

- 手元の shell の自由（任意のコマンドを打って結果を見ながら進める作業）
- plan の時点で先が決まらない作業を、1回の承認で終えること（待ちと、AWS が返す識別子は、承認の境界になる）
- 手元の経路での「承認した列だけ」の保証（検出と説明に置き換える）
- 二者承認

## 保証範囲

- 保証すること
  - CI の経路では、承認した digest の manifest の行だけが、生成し直した argv と一致し、制御ファイルと組み込みの拒否を通った操作として、用途の role で実行されること
  - 各行の意図と結果が、書き換えと削除のできない記録として残ること
  - 結果不明の行で後続が止まること
  - 承認行の無い要求が、CloudTrail の管理 event の照合で挙がること（配信された event に限る）
- 保証しないこと
  - 手元の経路で、承認した列の外の要求が実行されないこと（検出と説明だけを保証する）
  - 組み込みの拒否の一覧が、任意の実行と権限の昇格のすべての API を覆うこと（既定の拒否と、操作を literal で名指す `match` と、role の権限で補う）
  - CloudTrail の `requestID` と SDK の応答の要求 ID の一致（一致しない行は別の状態として記録する）
  - 記録の Put の、AWS の側の照合
  - 二者承認

## 検証方法

- Unit Test（`go test ./ops-migrate/...`）
  - 制御ファイルの検査の各条件の、落ちる例と通る例。条件は、未知の項目、重複した JSON の鍵、必須の欠け、空の `reason`、期限切れ、正規表現の解釈の失敗、`match` の形、死んだルール、`allow` と `approve` の部分的な重なり、規則0件。
  - 組み込みの拒否の一覧の各要素
  - argv の生成と生成し直しの一致
  - manifest の符号化の決定性と digest
  - 再開の各型と、結果不明の停止
  - 照合の状態の分け方
  - canary を本検査の前に同じ起動で当てる（ADR-0702 決定25）。
- 静的な検査：`ops-migrate check` を CI の必須検査に入れる（ADR-0702 決定5・19）。
- Policy Test：CI の用途の role の権限が、決定11 の組み込みの拒否の操作を含まず、記録先・鍵・trail・自身の権限を変えないこと（identity root の reference の plan）。
- Policy Test または Unit Test：証跡の Bucket の Object Lock の COMPLIANCE と、`s3:if-none-match` の強制と、削除の拒否。
- 採用の試験（sandbox、手動の起動）：AWS が受理した直後にプロセスを止め、同じ承認で再開しても二重に送らず、未確定の行を特定できること。verify が、機構を通らない要求を「承認行の無い要求」として挙げること。

## 影響

- ADR-0601 決定11 の閉じた一覧に、この経路を足す。
- ADR-0702 決定24・26・27 に、この機構の扱いを足す。決定24：SDK を使い、外部の道具を起動しない。決定26・27：手順の実行との関係と、CI での書き込み。
- この2つの改めは、CI の経路を入れる変更で、この ADR を Accepted にするのと同じ変更で行う。それまで、この ADR が定める経路は使わない。
- `scripts/go.mod` に AWS SDK for Go v2 の依存が入る。go-cooldown の窓と脆弱性の走査の対象になる。
- log-archive のアカウントに、証跡の Bucket と鍵を持つユースケース `ops-ledger` が増える。
- identity root（deployment-identity）に、env ごとの用途の role と boundary が増える。
- GitHub の environment が env ごとに2つ増え（`.github/settings/environments.json`）、env ごとの workflow が増える。
- 手順書は、この機構の make の入口を名指す。

## 見直し条件

- 所有者のほかに承認できる人が加わったとき（決定15 を二者承認へ）
- 結果不明の停止か、照合の「承認行の無い要求」が、平時に繰り返し起きるとき
- 組み込みの拒否の一覧の外に、任意の実行か権限の昇格になる操作が見つかったとき
- 記録の Put の独立の照合が要るとき（data event の費用と配信先の除外）
- `scripts/setup` の書き込みの入口を、この機構へ移すとき
- Terraform が、いまこの機構で行う操作を宣言として持てるようになったとき
