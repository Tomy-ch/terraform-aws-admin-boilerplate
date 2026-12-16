# ADR-0101: 記録の各版を Object Lock の既定の保持でロックし、現在の版を失効させない

- Status: Accepted
- Date: 2026-12-15
- Scope: ops-ledger
- Related: repository-wide/ADR-0606 (out-of-band-aws-operations), audit-evidence/ADR-0101 (object-lock-retention), ops-ledger/ADR-0001 (log-archive-placement)

## Context

ops-migrate の記録は、書いた後に誰も書き直せず消せないことを要る（repository-wide/ADR-0606 (out-of-band-aws-operations) 決定16）。S3 Object Lock の COMPLIANCE は、root を含めて誰も保持の期間を短縮できず、mode も変えられない。GOVERNANCE は `s3:BypassGovernanceRetention` を持つ主体が解除できる（Amazon S3 User Guide「Locking objects with Object Lock」）。Object Lock は版管理を前提とする。書き手は object ごとに保持を指定しないので、Bucket の既定の保持が無いと、書いた記録はすぐに消せる。

## Decision

1. Bucket の作成時に Object Lock を有効にし、版管理を有効にする。
2. 既定の保持は、env が log-archive なら COMPLIANCE で入力 `retention_days` の日数、sandbox なら GOVERNANCE の1日とする。
3. `retention_days` は 365 以上 3653 以下の整数とする。log-archive の値は、audit-evidence の保管庫と同じ 365 から始める。COMPLIANCE の保持は延ばせても縮められないので、短い側から入る。
4. lifecycle は、現在の版を失効させない。非現在の版を1日で失効させ、失効した delete marker を消すだけにする。保持の日数を縮めた後に、lifecycle が保持の中の key に delete marker を置くと、同じ key への条件付きの書き込みがまた通り、記録を書き換えたのと同じになるからである。記録は小さく、保管の費用は小さい（見込み：1件の object は manifest でも数 KB、意図と結果は1 KB 前後で、1回の移行は行の数の2倍と数件の object になる。月に10回・1回10行で、年に数千件・数 MB の水準である。推測で、実際の件数は記録の Bucket の一覧で測る）。
5. 保持の日数を過ぎた記録を消すときは、Bucket Policy の版の削除（`s3:DeleteObjectVersion`）の拒否を外す変更を Git で入れ、保持の過ぎた版だけを版 ID を名指して、人が消す。版 ID の無い削除（保持の中の key に delete marker が置けると、同じ key がまた書ける）の拒否は外さない。版 ID を名指す削除に `s3:DeleteObject` の許可も要るかは、Amazon S3 User Guide と API Reference の記述が食い違う。要るなら、`s3:DeleteObject` の拒否を、条件キー `s3:versionid` の無い要求に限る形に替える。手順は、消す時に実際の要求で確かめる。lifecycle では消さない。
6. sandbox だけ、destroy で object を消す（`force_destroy`）。

## 検討した代替案

### 案A: GOVERNANCE を log-archive でも使う

`s3:BypassGovernanceRetention` を持つ主体（break-glass）が記録を消せる。記録される主体が消せない、という目的に合わない。採らない。

### 案B: 保持を長く（例 2557日）始める

COMPLIANCE は縮められないので、要らない長さの費用を後から戻せない。必要になったら延ばす。採らない。

### 評価

| 評価軸 | 案A | 案B | 採用案 |
| --- | --- | --- | --- |
| Security | 低 | 高 | 高 |
| Testability | 高 | 高 | 高 |
| Contract Clarity | 中 | 高 | 高 |
| Maintainability | 中 | 低（戻せない費用） | 高 |
| Scope Control | 中 | 中 | 高 |

評価軸の定義は repository-wide/ADR-0101 (architecture-principles) を参照する。

## 意図的に捨てるもの

- 保持の期間の中で、誤って書いた記録を消すこと
- 365日より短い保持
- 保持の後に記録を自動で消すこと

## 保証範囲

- 保証すること: log-archive で、既定の保持が COMPLIANCE の入力の日数であり、lifecycle が現在の版を失効させないこと。sandbox で GOVERNANCE の1日であること
- 保証しないこと: COMPLIANCE の保持の中の版の削除が、実際の AWS で拒まれること（sandbox の複製は GOVERNANCE・1日で見る）。lifecycle が保持の後に非現在の版と delete marker を消すこと。決定5 の問い（版 ID を名指す削除に `s3:DeleteObject` の許可も要るか）を、sandbox の複製が答えること。Bucket Policy が `s3:DeleteObject` と `s3:DeleteObjectVersion` の両方を拒むので、複製の拒否の確かめはどちらの文が効いたかを区別できない

## 検証方法

- Unit Test（`tests/ledger.tftest.hcl`）: log-archive と sandbox の既定の保持と `force_destroy`
- Unit Test（`internal/ledger-bucket/tests/bucket.tftest.hcl`）: 版、lifecycle が現在の版の失効を持たないこと
- Contract Test（`tests/validation.tftest.hcl`）: `retention_days` の範囲
- Integration（sandbox）（`make ci-test-sandbox-ops-ledger`、`scripts/replica-probe-ops-ledger`）: 実際の Bucket の既定の保持が GOVERNANCE・1日であること（`settings`）、書いた版に GOVERNANCE・1日の保持が掛かること（`write` の W2）、書いた版への legal hold の変更・保持の延長・版を指定しない削除・版の削除・bypass を付けた版の削除・COMPLIANCE への変更が Bucket Policy の明示の Deny で拒まれること（`lock`）、destroy が保持の中の版を残した Bucket を消せること

## 影響

- log-archive に置いた後は、保持の日数を縮められず、Bucket も保持の間は消せない。

## 見直し条件

- 記録を365日より長く残す要件が出たとき（`retention_days` を延ばす）
