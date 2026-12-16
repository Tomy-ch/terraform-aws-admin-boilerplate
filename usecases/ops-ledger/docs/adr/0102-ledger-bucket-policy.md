# ADR-0102: Bucket Policy は、主体の例外を持たない Deny と、env ごとの書き手と読み手への Allow だけを持つ

- Status: Accepted
- Date: 2026-12-15
- Scope: ops-ledger
- Related: repository-wide/ADR-0606 (out-of-band-aws-operations), repository-wide/ADR-0301 (least-privilege-policy), audit-evidence/ADR-0102 (archive-bucket-policy), ops-ledger/ADR-0101 (object-lock-retention)

## Context

記録の書き手は、各 env の ops-migrate の plan と apply の role である（repository-wide/ADR-0606 (out-of-band-aws-operations) 決定12）。書き手は自分の env の記録だけを書き、key が在れば失敗する条件付きの書き込みで書く（同 決定16）。S3 は、Bucket Policy の条件キー `s3:if-none-match` で条件付きの書き込みを強制できる（Amazon S3 User Guide「Enforce conditional writes」）。別のアカウントの主体の書き込みは、Bucket Policy と主体の IAM policy の両方の許可を要る。

## Decision

1. Bucket Policy は、次の Deny を、主体の例外を持たずに持つ。
   - TLS でない要求
   - `s3:if-none-match` の無い `s3:PutObject`
   - 入力 `writers` の role でない主体の `s3:PutObject`
   - object と版の削除
   - 保持と legal hold の変更、governance の保持の迂回
   - 書き込みで保持か legal hold を指定すること
   - 記録の鍵を名指さない SSE-KMS の書き込みと、SSE-KMS でない書き込み（header を省けば、Bucket の既定の暗号化が記録の鍵で暗号化する。`aws:kms` を指定して鍵を省くと、AWS managed key で暗号化される）
   - 複製の書き込み
2. 入力 `writers` の env ごとに、その env の role が、key の接頭辞 `<env>/` の外へ書くことを Deny で拒む。同じアカウントの role にも効かせるため、Allow でなく Deny で限る。
3. 入力 `writers` は、env ごとに plan の role と apply の role を分けて受ける（repository-wide/ADR-0606 (out-of-band-aws-operations) 決定12）。plan の role には、実行 ID の manifest（`<env>/<実行 ID>/manifest.json`）だけへの `s3:PutObject` を許し、その外への書き込みを Deny で拒む。Bucket Policy は実行 ID を知らないので、`<env>/*/manifest.json`（`*` は `/` もまたぐ）で限る。その実行 ID の key への限定は、主体の IAM policy も静的で実行 ID を知らないので、どちらの Allow を絞っても成り立たず、アカウントによらず要る。session と実行 ID を結ぶ仕組み（session で使える OIDC の claim か `aws:SourceIdentity` を policy 変数にした Deny）か、session policy で強制する。どれにするかは、書き手の role を作る変更で決める。apply の role（CI の apply の role と、手元の経路の break-glass の role。同 決定19）には、`<env>/` の下への `s3:PutObject` を許す。入力 `readers` の env ごとに、その env の role に `<env>/` の下の一覧と読み取りを許す。1つの role を、plan と apply の両方、2つの env、書き手と読み手の両方に置かない。
4. 書き手は ops-migrate の role だけとし、AWS のサービスと人の主体に書き込みを許さない。
5. `writers` と `readers` は IAM role の ARN の完全一致（path を持ってよい）で受け、ワイルドカード・root・user を受けない。
6. Bucket と鍵と配送の設定を、log-archive の CI の apply の role の外から変えさせない統制（audit-evidence/ADR-0105 (vault-config-changed-only-by-ci-apply) と同じ形）は、このユースケースを env から呼ぶ変更で決める。

## 検討した代替案

### 案A: 書き手を env ごとの Deny でなく、role の tag と policy 変数で限る

key の接頭辞を `${aws:PrincipalTag/...}` で組めば、文の数は env の数に依らない。ただし、tag を変えられる主体が、書ける範囲を変えられる。採らない。

### 案B: 条件付きの書き込みを、書き手の約束だけで保つ

書き手の不具合で、既に在る key を上書きできる。権限で拒む。採らない。

### 評価

| 評価軸 | 案A | 案B | 採用案 |
| --- | --- | --- | --- |
| Security | 中 | 低 | 高 |
| Testability | 中 | 低 | 高 |
| Contract Clarity | 中 | 中 | 高 |
| Maintainability | 高 | 高 | 中（env ごとの文） |
| Scope Control | 中 | 中 | 高 |

評価軸の定義は repository-wide/ADR-0101 (architecture-principles) を参照する。

## 意図的に捨てるもの

- 記録の書き直しと削除
- ops-migrate のほかの書き手

## 保証範囲

- 保証すること: Bucket Policy の文が決定1〜3 の形と並びであること
- 保証しないこと: Bucket と鍵の設定を変える操作が拒まれること（決定6）。書き手の IAM policy が、この Bucket Policy の許可と一致すること（書き手の role を持つ `deployment-identity` が見る）。実際の AWS で、書き手でない主体の書き込み、plan の書き手の manifest の外の書き込み、複製の書き込み、別のアカウントの書き手と読み手の要求が、期待どおりに拒まれるか通ること（sandbox の複製は、検証の role だけを env `sandbox` の apply の書き手に置く1つのアカウントの構成である）。どの文が拒否を決めたか（複製は拒否の種類だけを見る）

## 検証方法

- Unit Test（`internal/ledger-bucket/tests/policy.tftest.hcl` の `statements`）: Bucket Policy の文の完全一致
- Contract Test（`tests/validation.tftest.hcl`）: `writers`・`readers` の受ける形と拒む形
- Integration（sandbox）（`make ci-test-sandbox-ops-ledger`、`scripts/replica-probe-ops-ledger`）: 実際の AWS で、TLS でない要求、`If-None-Match` の無い put、同じ key への2回目の条件付きの put（412）、env の接頭辞の外の key、記録の鍵でない暗号化（AES256・鍵を省いた `aws:kms`・アクセスログの鍵）、保持と legal hold の変更、版の削除、保持か legal hold を指定する put が拒まれ、記録の鍵の条件付きの put が通ること

## 影響

- env を足すと、Bucket Policy の文が2つ（範囲の Deny と書き込みの Allow）と、読み手が在れば2つ増える。

## 見直し条件

- 書き手の env が増えて、Bucket Policy の長さの上限に近づいたとき
