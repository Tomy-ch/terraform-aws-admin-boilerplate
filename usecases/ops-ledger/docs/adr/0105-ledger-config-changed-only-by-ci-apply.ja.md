> このファイルは `0105-ledger-config-changed-only-by-ci-apply.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# ADR-0105: 記録の Bucket・鍵・配送は、log-archive の CI の apply の role の外から変えさせない

- Status: Accepted
- Date: 2026-12-16
- Scope: ops-ledger
- Related: ops-ledger/ADR-0102 (ledger-bucket-policy), ops-ledger/ADR-0201 (ledger-key), audit-evidence/ADR-0105 (vault-config-changed-only-by-ci-apply), organization-baseline/ADR-0101 (organizational-units-and-policies), repository-wide/ADR-0606 (out-of-band-aws-operations)

## Context

記録の Bucket Policy は object の削除・上書き・保持の変更を拒むが、Bucket Policy そのものの書き換えと削除、Object Lock の既定の保持・暗号化・lifecycle の変更、鍵の停止と Key Policy の書き換え、サーバーアクセスログの配送の削除は拒まない（ops-ledger/ADR-0102 (ledger-bucket-policy) 決定6）。log-archive のアカウントで S3・KMS・CloudWatch Logs の管理の権限を持つ主体は、これらを変えて、まだ書かれていない記録を守りの外に出すか、記録の書き込みを止められる。既に書かれた版は COMPLIANCE の保持が守る（ops-ledger/ADR-0101 (object-lock-retention)）。

SCP の付け先は `organization-baseline` が持ち、何を拒むかは守る設定の持ち主が決める（organization-baseline/ADR-0101 (organizational-units-and-policies) 決定5）。証跡の保管庫は、同じ log-archive のアカウントで、同じ例外（log-archive の CI の apply の role）の SCP `protect-log-vault` を持つ（audit-evidence/ADR-0105 (vault-config-changed-only-by-ci-apply)）。

このユースケースを log-archive で呼ぶとき、CI の経路の記録の構成物の名前は `<project>-log-archive-ops-ledger` で始まる（Bucket・2つの鍵の alias・アクセスログの Log Group・delivery source と delivery destination）。手元の経路の記録の構成物（Bucket・鍵の alias・delivery source）の名前は `<project>-log-archive-ops-local` で始まり、Log Group と delivery destination は CI の経路と共有する。鍵の ARN は作成まで決まらない。alarm と role は持たない。

記録の構成物の名前は `<project>-log-archive-ops-ledger` で始まり、そのアクセスログの Log Group の resource policy の書き込みは、保管庫と共有の `DenyVaultLogResourcePolicyChange` が、log-archive の CI の apply の role の外に拒む。

## Decision

1. 記録の構成物を変える Action を、SCP `protect-log-vault` の、保管庫と同じ文で拒む。各文の Resource と alias の条件に、保管庫の値と並べて記録の値を置く。`<l>` は `<project>-log-archive-ops-ledger`、`<m>` は手元の経路の記録の `<project>-log-archive-ops-local` とする。

   | 対象 | Action | Resource |
   | --- | --- | --- |
   | Bucket | audit-evidence/ADR-0105 決定1 の Bucket の行と同じ | `arn:aws:s3:::<l>-*`・`arn:aws:s3:::<m>-*` |
   | 鍵 | audit-evidence/ADR-0105 決定1 の鍵の行と同じ | `arn:aws:kms:*:*:key/*`（条件 `ForAnyValue:StringLike` の `kms:ResourceAliases` に `alias/<l>*` と `alias/<m>*` を足す） |
   | alias | audit-evidence/ADR-0105 決定1 の alias の行と同じ | `arn:aws:kms:*:*:alias/<l>*`・`arn:aws:kms:*:*:alias/<m>*` |
   | 配送と Log Group | audit-evidence/ADR-0105 決定1 の配送と Log Group の行と同じ | `delivery-destination:<l>*`・`delivery-source:<l>*`・`delivery-source:<m>*`・`log-group:<l>*`（いずれも `arn:aws:logs:*:*:` の後。delivery destination と Log Group は2つの Bucket で共有する。`delivery:*` と、CloudWatch Logs の resource policy の文は保管庫と共有する） |

   新しい SCP を作らない。例外と付け先と拒む Action が保管庫と同じで、文を分けると同じ Action の並びを2か所で持つ。
2. 例外は log-archive の CI の apply の role だけとし、その ARN のアカウントを log-archive のアカウントの ID に限る（Security の OU のほかのアカウントの同名の role は例外に入らない）。文は保管庫と共有するので、保管庫の例外も同じに限る。Bucket の文は、保管庫と同じく `Null` の `aws:AssumedRoot` を `true` に限り、`sts:AssumeRoot` の root のセッションを例外にする（回復の経路。organization-baseline/ADR-0101 決定8、audit-evidence/ADR-0105 決定6）。
3. break-glass の role を例外にしない（organization-baseline/ADR-0101 (organizational-units-and-policies) 決定9、`PLAN-ORG-05`）。記録の構成物が壊れたときの回復は、audit-evidence/ADR-0105 決定3 と同じく CI の apply の経路で行う。
4. 記録の構成物の作成と変更は、log-archive の CI の apply の role だけが行う。手元の apply（break-glass の role）は、既にある `DenyVaultLogResourcePolicyChange` で止まる。そのため、記録の Bucket は CI の昇格の apply で作る。
5. 鍵は ARN を名前から組めないので、`kms:ResourceAliases` で記録の3つの鍵（CI の記録の鍵、手元の経路の記録の鍵、アクセスログの鍵）に限る。alias の作成・付け替え・削除を同じ SCP で拒むので、例外の外の主体は鍵から alias を外して条件を外せない（audit-evidence/ADR-0105 決定4 と同じ）。

## 検討した代替案

### 案A: 新しい SCP `protect-ops-ledger` を作る

所有の境界が SCP の単位で分かれる。しかし Action の並びと例外を保管庫の SCP と二重に持つ。付け先ごとの SCP の数の上限にも1つ近づく。

### 案B: Bucket Policy と Key Policy の自己防衛だけにする

Bucket Policy は、Bucket の管理の権限を持つ主体の `s3:PutBucketPolicy` を拒めない（Bucket Policy の書き換えで拒否そのものを外せる）。

### 案C: break-glass の role も例外にする

audit-evidence/ADR-0105 の案A と同じ理由で採らない。決定4 の apply の順の縛りは、例外を足さずに順で解く。

### 評価

| 評価軸 | 案A | 案B | 案C | 採用案 |
| --- | --- | --- | --- | --- |
| Security | 高 | 低（管理の権限で外せる） | 中（変えられる主体が増える） | 高 |
| Testability | 高 | 中 | 中 | 高（`PLAN-ORG-11`） |
| Contract Clarity | 高 | 中 | 低（例外の規則が2つになる） | 中（中身の持ち主が2つの ADR に分かれる） |
| Maintainability | 低（Action の並びの二重） | 高 | 中 | 高 |
| Scope Control | 中 | 高 | 中 | 高 |

評価軸の定義は repository-wide/ADR-0101 (architecture-principles) を参照する。

## 意図的に捨てるもの

- break-glass で、CI の経路を通さずに記録の構成物の設定を直すこと
- SCP の拡張を、記録の構成物の作成より先に当てること

## 保証範囲

- 保証すること: `protect-log-vault` が決定1 の Action を決定1 の Resource と alias について拒み、例外が log-archive の CI の apply の role と、Bucket の文の root のセッションだけであること（`PLAN-ORG-11`）
- 保証しないこと: 管理アカウントの主体の操作。SCP は管理アカウントに効かない
- 保証しないこと: 手元の経路の記録の構成物を作ってから SCP に `<m>` を足すまでの間、例外の外の主体がそれを変えられないこと。手元の経路は、SCP の後に使い始める（docs/setup/ops-migrate.md）
- 保証しないこと: 鍵に記録の alias が付いていない間と、alias の変更が鍵の認可に届くまでの間の、例外の外の主体の鍵の操作（audit-evidence/ADR-0105 の保証しないことと同じ性質）
- 保証しないこと: 記録の Bucket の inventory の設定（`s3:PutInventoryConfiguration`）を拒むこと。inventory は object の一覧を別の Bucket へ出すだけで、記録の中身・保持・書き込みを変えない
- 保証しないこと: `sts:AssumeRoot` の root のセッションによる、記録の Bucket の Bucket Policy の解除と設定の変更。Bucket の文は、保管庫と同じく root のセッションを例外にする（回復の経路。organization-baseline/ADR-0101 決定8）
- 保証しないこと: SCP が実際に要求を拒むこと。記録の文は保管庫の文に Resource を足したもので、実環境では試さない。文書の一致だけを `PLAN-ORG-11` と Unit Test が見る（organization-baseline/ADR-0101 の保証しないこと）

## 検証方法

- Unit Test: `usecases/organization-baseline/internal/organization/tests/organization.tftest.hcl` の `vault_scp` が、`protect-log-vault` の Bucket・鍵・alias・配送と Log Group の文の Resource と alias の条件に記録の値が在ることを、`vault_scp_project` が記録の値を project から組むことを固定する
- Policy Test（`make tf-policy`）: `PLAN-ORG-11` が、記録の Bucket・alias・Log Group・delivery source・delivery destination（`ledger-*` の種類）と、手元の経路の記録の Bucket・alias・delivery source（`<m>`）について決定1 の Action を Deny の文が拒み、鍵の Action を拒む文が記録の alias を条件に持ち、例外が log-archive の CI の apply の role だけで、記録の Resource の project がその role の project と同じであることを見る。`PLAN-ORG-05` が break-glass を例外にしないことを見る
- 決定2・4: `vault_scp` と `vault_scp_project` が、例外を log-archive のアカウントの ID で組むことを、`PLAN-ORG-11` が、例外の ARN がそのアカウントの role であることと、鍵の文の条件が例外と alias の2つだけであることを見る。

## 影響

- このユースケースに構成物を足す変更は、それを変える Action と Resource を `protect-log-vault` に足し、`PLAN-ORG-11` と `vault_scp` を同じ変更で改める
- 構成物の名前の先頭（`<project>-<env>-ops-ledger`）を変える変更は、`protect-log-vault` の Resource と alias の条件も改める
- SCP の文書が長くなる。付け先ごとの SCP の文書の長さの上限に近づけば、見直し条件に当たる

## 見直し条件

- `protect-log-vault` の文書の長さが、SCP の文書の長さの上限に近づいたとき（案A へ分ける）
- break-glass を例外にする SCP の決定（organization-baseline/ADR-0101 決定9）が変わったとき
