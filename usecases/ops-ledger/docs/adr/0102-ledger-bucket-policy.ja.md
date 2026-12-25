> このファイルは `0102-ledger-bucket-policy.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# ADR-0102: Bucket Policy は、主体の例外を持たない Deny と、env ごとの書き手と読み手への Allow だけを持つ

- Status: Accepted
- Date: 2026-12-15
- Scope: ops-ledger
- Related: repository-wide/ADR-0606 (out-of-band-aws-operations), repository-wide/ADR-0301 (least-privilege-policy), audit-evidence/ADR-0102 (archive-bucket-policy), ops-ledger/ADR-0101 (object-lock-retention)

## Context

記録の書き手は、各 env の ops-migrate の plan と apply の role（repository-wide/ADR-0606 (out-of-band-aws-operations) 決定12）と、手元の経路の break-glass の role（同 決定19）である。書き手は自分の env の記録だけを書き、key が在れば失敗する条件付きの書き込みで書く（同 決定16）。S3 は、Bucket Policy の条件キー `s3:if-none-match` で条件付きの書き込みを強制できる（Amazon S3 User Guide「Enforce conditional writes」）。別のアカウントの主体の書き込みは、Bucket Policy と主体の IAM policy の両方の許可を要る。

## Decision

決定1・2・4・5 は、各 Bucket の書き手（CI の記録の Bucket は入力 `writers`、手元の経路の記録の Bucket は入力 `local_writers`）について読む。

1. Bucket Policy は、次の Deny を、主体の例外を持たずに持つ。
   - TLS でない要求
   - `s3:if-none-match` の無い `s3:PutObject`
   - 入力 `writers` の role でない主体の `s3:PutObject`
   - object と版の削除
   - 保持と legal hold の変更、governance の保持の迂回
   - 書き込みで legal hold を指定すること。書き込みで、既定と違う mode の保持か、残りの日数が既定の日数と違う保持を指定すること（header を省いた書き込みが既定の保持の値で条件キーを持つかは公式に記載が無いので、キーの有無でなく値で拒む）
   - 記録の鍵を名指さない SSE-KMS の書き込みと、SSE-KMS でない書き込み（header を省けば、Bucket の既定の暗号化が記録の鍵で暗号化する。`aws:kms` を指定して鍵を省くと、AWS managed key で暗号化される）
   - 複製の書き込み
2. 入力 `writers` の env ごとに、その env の role が、key の接頭辞 `<env>/` の外へ書くことを Deny で拒む。同じアカウントの role にも効かせるため、Allow でなく Deny で限る。
3. 入力 `writers` は、env ごとに plan の role と apply の role を分けて受ける（repository-wide/ADR-0606 (out-of-band-aws-operations) 決定12）。
   - plan の role には、自分の session の manifest（`<env>/${aws:userid}/manifest.json`）だけへの `s3:PutObject` を許す。assumed-role の session の `aws:userid` は `<role の ID>:<session の名前>` で（IAM User Guide「IAM policy elements: Variables and tags」の Principal key values）、session の名前は ops-migrate の実行 ID である（ops-migrate は session の名前を実行 ID にし、apply と照合は manifest の AssumedRoleId から key を組み直して照らす。repository-wide/ADR-0606 決定12）。manifest の key は `<env>/<plan の role の ID>:<実行 ID>/manifest.json` になり、plan はその key を組んで出し、apply と照合は渡された key と版 ID で読む。Allow の Resource に policy 変数を置き、Deny の NotResource には置かない（NotResource での置き換えは公式に記載が無い）。その外への書き込みは、変数を持たない Deny（`<env>/*/manifest.json` の外）で拒む。主体の IAM policy の Allow も同じ Resource にする（deployment-identity/ADR-0201 決定24）。別のアカウントの plan の role は両方の Allow を要し、同じアカウントの plan の role はどちらの Allow でも通るので、両方を同じ Resource に限る。
   - apply の role（CI の apply の role）には、`<env>/` の下への `s3:PutObject` を許す。apply の role にも、自分の env の `<env>/` の下の版の一覧（`s3:ListBucketVersions`）と、版 ID を添えた読み取り（`s3:GetObjectVersion`）だけを許す。apply は、書く前に、承認した manifest と同じ実行 ID の試行の記録を、版 ID で読むからである（repository-wide/ADR-0606 決定12・14）。この読み取りは、入力 `readers` を経ずに、この決定が apply の役割に与える。
   - 入力 `readers` の env ごとに、その env の role に `<env>/` の下の版の一覧（`s3:ListBucketVersions`）と、版 ID を添えた読み取り（`s3:GetObjectVersion`）だけを許す。
   - 1つの role を、plan と apply の両方、2つの env、`writers`・`readers`・`local_writers` の2つ以上に置かない。
4. 書き手は ops-migrate の role だけとし、AWS のサービスと人の主体に書き込みを許さない。
5. `writers` と `readers` は IAM role の ARN の完全一致（path を持ってよい）で受け、ワイルドカード・root・user を受けない。
6. Bucket と鍵と配送の設定を、log-archive の CI の apply の role の外から変えさせない統制（audit-evidence/ADR-0105 (vault-config-changed-only-by-ci-apply) と同じ形）は、ops-ledger/ADR-0105 (ledger-config-changed-only-by-ci-apply) が持つ。
7. 手元の経路（repository-wide/ADR-0606 決定19）の記録の Bucket（ops-ledger/ADR-0001 決定1・3）の Bucket Policy は、決定1・2・4・5 と同じ形とし、入力 `local_writers` の env ごとの break-glass の role を、決定3 の apply の role と同じに扱う（`<env>/` の下への書き込みと、版の一覧と版 ID を添えた読み取り）。plan の書き手と読み手を持たない。Allow の Principal は、CI の記録の Bucket では `writers`・`readers` の role だけを、手元の経路の記録の Bucket では `local_writers` の role だけを名指す。

## 検討した代替案

### 案A: 書き手を env ごとの Deny でなく、role の tag と policy 変数で限る

key の接頭辞を `${aws:PrincipalTag/...}` で組めば、文の数は env の数に依らない。ただし、tag を変えられる主体が、書ける範囲を変えられる。採らない。

### 案B: 条件付きの書き込みを、書き手の約束だけで保つ

書き手の不具合で、既に在る key を上書きできる。権限で拒む。採らない。

### 案C: apply の job が、読み手の role を別に引き受ける

1つの job は1つの environment しか持たず（deployment-identity/ADR-0101 決定3）、読みの job を分けると、artifact で渡す値の完全性を失う。採らない。

### 案D: plan の role の実行 ID への限定を、session policy で課す

session policy は呼び手が自分に課すだけで、強制できず、Policy Test で見えない。Bucket Policy の Allow の `${aws:userid}` で限る形を採る。

### 評価

| 評価軸 | 案A | 案B | 案C | 案D | 採用案 |
| --- | --- | --- | --- | --- | --- |
| Security | 中 | 低 | 中（渡す値の完全性を失う） | 低（強制できない） | 高 |
| Testability | 中 | 低 | 中 | 低（Policy Test で見えない） | 高 |
| Contract Clarity | 中 | 中 | 中 | 中 | 高 |
| Maintainability | 高 | 高 | 中（job が増える） | 高 | 中（env ごとの文） |
| Scope Control | 中 | 中 | 高 | 高 | 高 |

評価軸の定義は repository-wide/ADR-0101 (architecture-principles) を参照する。

## 意図的に捨てるもの

- 記録の書き直しと削除
- ops-migrate のほかの書き手

## 保証範囲

- 保証すること: Bucket Policy の文が決定1〜3 の形と並びであること。plan の role の書き込みの Allow が、自分の session の manifest の key だけを名指すこと。apply の role が、自分の env の記録の一覧と読み取りを持つこと。手元の経路の記録の Bucket の Bucket Policy が、決定7 の形で、Allow に `local_writers` の role だけを名指すこと。CI の記録の Bucket の Allow が break-glass の role を名指さないこと
- 保証しないこと: Bucket と鍵の設定を変える操作が拒まれること（決定6）。書き手の IAM policy が、この Bucket Policy の許可と一致すること（書き手の role を持つ `deployment-identity` が見る）。実際の AWS で、書き手でない主体の書き込み、plan の書き手の manifest の外の書き込み、複製の書き込み、別のアカウントの書き手と読み手の要求が、期待どおりに拒まれるか通ること。実際の AWS で、TLS でない要求、`If-None-Match` の無い put、同じ key への2回目の条件付きの put、env の接頭辞の外の key、記録の鍵でない暗号化（AES256・鍵を省いた `aws:kms`・アクセスログの鍵）、保持と legal hold の変更、版の削除、既定より短い保持と長い保持か legal hold を指定する put が拒まれ、記録の鍵の条件付きの put が通ること（Unit Test と Policy Test は文書の形だけを見る）。どの文が拒否を決めたか。実際の要求で、`:` を含む key への書き込みが通ることと、別のアカウントの plan の role の要求で `${aws:userid}` が置き換わること（最初の dev の ops-plan の起動で確かめる）。plan の role を作り直すと role の ID が変わり、manifest の key の形が変わること（前の key の manifest は残り、読みは渡された key と版 ID で引くので壊れない）。既定と違う mode の保持を指定する書き込みが、実際の AWS で拒まれること。既定と1日に満たない差の保持が拒まれること（残りの日数の数え方は公式に記載が無い）。既定と同じ mode と日数の保持を明示する書き込みが通ること（記録の書き手は保持を指定しない）。保持の期限を指定する書き込みが残りの日数の条件キーを持つこと（持たなければ短い保持と長い保持の拒否は効かない。保持を指定する put-object が `s3:PutObjectRetention` の認可も受けるかは公式に記載が無い）

## 検証方法

- Unit Test（`internal/ledger-bucket/tests/policy.tftest.hcl` の `statements`）: Bucket Policy の文の完全一致。`lock_on_write_follows_retention` で、書き込みの保持の拒否が入力の既定の mode と日数を比べること
- Policy Test（`plan.env_ops_ledger` の `PLAN-OPL-04`）: log-archive の workload root の mock の plan で、plan の role を名指す Allow が、その env の plan の role だけに `<env>/${aws:userid}/manifest.json` への `s3:PutObject` だけを許すこと。手元の経路の記録の Bucket に `PLAN-OPL-00`〜`05` を同じに当て、break-glass の role だけが `<env>/*` への `s3:PutObject` と版の一覧・読み取りを持つこと
- Contract Test（`tests/validation.tftest.hcl`）: `writers`・`readers` の受ける形と拒む形

## 影響

- env を足すと、Bucket Policy の文が、plan と apply の書き手の範囲の Deny と書き込みの Allow で4つ、読み手か apply の書き手が在れば一覧と読み取りで2つ増える。
- 手元の経路の記録の Bucket の Bucket Policy は、env ごとに書き手の範囲の Deny と書き込みの Allow と一覧と読み取りの Allow を持つ。長さの試験は、両方の Bucket について上限の内であることを見る。

## 見直し条件

- 書き手の env が増えて、Bucket Policy の長さの上限に近づいたとき
