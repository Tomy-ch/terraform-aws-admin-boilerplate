> このファイルは `0001-log-archive-placement.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# ADR-0001: 記録の Bucket を log-archive のアカウントに経路ごとに1つずつ置く

- Status: Accepted
- Date: 2026-12-15
- Scope: ops-ledger
- Related: repository-wide/ADR-0606 (out-of-band-aws-operations), audit-evidence/ADR-0001 (log-archive-placement)

## Context

repository-wide/ADR-0606 (out-of-band-aws-operations) 決定16 は、ops-migrate の記録を、log-archive のアカウントの専用の証跡の Bucket に置き、その Bucket をこのユースケースが持つと定めた。記録は、記録される操作を行う主体（各 env の CI の role と break-glass）から消せない場所に要る。log-archive のアカウントは、組織の証跡の保管庫（audit-evidence）を持ち、ほかのアカウントの主体が設定を変えられない場所として扱われている。

## Decision

1. 記録の Bucket は、log-archive のアカウントの provider の region に、経路ごとに1つずつ置く（CI の経路と手元の経路。repository-wide/ADR-0606 決定16）。どちらも、env ごとの記録を key の接頭辞 `<env>/` で分ける。
2. 入力 `env` は `log-archive` だけを受ける。
3. Bucket の名前は `<project>-<env>-ops-ledger-<account>-<region>-an` とし、account regional namespace で作る。手元の経路の記録の Bucket の名前は `<project>-<env>-ops-local-<account>-<region>-an` とする。
4. このユースケースを env/log-archive から呼ぶのは、書き手の role が在った後とする（ADR-0201 (ledger-key) 決定4）。

## 検討した代替案

### 案A: env ごと（アカウントごと）に Bucket を置く

記録される主体と同じアカウントに記録を置くと、そのアカウントの break-glass の role（`AdministratorAccess`）が、Bucket Policy と鍵を書き換えて、その後の記録を止められる。COMPLIANCE は既に書いた版を守るが、書かれる前の記録は守らない。採らない。

### 案B: audit-evidence の保管庫に置く

保管庫の書き手は AWS のサービスだけで、人と CI の主体は object を書かない（audit-evidence/ADR-0102 (archive-bucket-policy)）。その不変を崩す。採らない。

### 評価

| 評価軸 | 案A | 案B | 採用案 |
| --- | --- | --- | --- |
| Security | 低（記録される主体が記録先を変えられる） | 中（保管庫の書き手の不変が崩れる） | 高 |
| Testability | 中 | 中 | 高 |
| Contract Clarity | 中 | 低 | 高 |
| Maintainability | 低（Bucket が env の数だけ） | 中 | 高 |
| Scope Control | 中 | 低 | 高 |

評価軸の定義は repository-wide/ADR-0101 (architecture-principles) を参照する。

## 意図的に捨てるもの

- アカウントごとに独立した記録先
- log-archive のアカウントが使えないときの記録（repository-wide/ADR-0606 (out-of-band-aws-operations) の手元の経路の記録も、log-archive の手元の経路の記録の Bucket に書く）

## 保証範囲

- 保証すること: 入力 `env` が log-archive であり、Bucket の名前が決定3 の2つの形であること
- 保証しないこと: 実際に置くアカウント（呼ぶ root と、その資格情報が決める）。このユースケースが env/log-archive から呼ばれていること（決定4 の後）

## 検証方法

- Contract Test（`tests/validation.tftest.hcl`）: `env` が log-archive の外なら拒む
- Unit Test（`tests/ledger.tftest.hcl`）: Bucket の名前
- Unit Test（`internal/ledger-bucket/tests/bucket.tftest.hcl`）: Bucket の namespace

## 影響

- log-archive のアカウントに、Bucket 2つと鍵3つと Log Group が増える（env から呼ぶ変更の後）。

## 見直し条件

- 記録を複数のリージョンに置く要件が出たとき
- log-archive のアカウントの役割が変わったとき
