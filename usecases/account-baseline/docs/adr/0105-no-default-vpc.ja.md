> このファイルは `0105-no-default-vpc.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# ADR-0105: 既定の VPC を、6つのアカウントの既定で有効な全リージョンで消し、在れば plan を止める

- Status: Accepted
- Date: 2026-12-14
- Scope: account-baseline
- Related: repository-wide/ADR-0206, repository-wide/ADR-0209, repository-wide/ADR-0401, repository-wide/ADR-0601, repository-wide/ADR-0702, account-baseline/ADR-0101, account-baseline/ADR-0201, organization-baseline/ADR-0101, deployment-identity/ADR-0201

## Context

アカウントのリージョンごとに、AWS は既定の VPC を作る。既定の VPC は Internet Gateway と、public IP を自動で割り当てる既定の subnet を持ち、subnet を指定しない起動はそこへ置かれる。既定の VPC はアカウント×リージョンに1つで、持ち主はアカウント単位の安全側の設定を持つこのユースケースである（所有者の決定、2026-12-14）。

AWS Control Tower は、Account Factory で作るアカウントと landing zone の管理アカウントで、統制するリージョンの既定の VPC を消す（Control Tower User Guide）。Security Hub の EC2 のコントロールには、既定の VPC が無いことを見るものが無く、EC2.9（instance の public IPv4）と EC2.15（subnet の public IP の自動割当て）が、既定の VPC と既定の subnet を原因として挙げる。

メンバーアカウントでは、使うリージョンの外への要求を SCP が拒み、例外は CI の plan・apply の role と、立ち上げの中のメンバーアカウントの break-glass の role である（organization-baseline/ADR-0101 (organizational-units-and-policies) 決定9・12）。
管理アカウントには SCP が効かない。

## Decision

1. 6つのアカウントの、repository-wide/ADR-0209 (default-regions-for-regional-controls) 決定2 の集合のすべてのリージョンで、既定の VPC を持たない。対象は、管理アカウントを含む6つのアカウントと集合の17リージョンの組である。
2. 既に在る既定の VPC は、所有者が repository-wide/ADR-0702 (repository-operations-substrate) 決定27 の書き込みの入口で一度だけ消す（repository-wide/ADR-0601 (change-delivery-path) 決定11 の例外）。メンバーアカウントでは、立ち上げの間に、そのアカウントの break-glass の role で消す（organization-baseline/ADR-0101 決定9）。立ち上げを閉じる変更は、そのアカウントの集合の17リージョンのどれかに既定の VPC が在るか、読めなければ、リリース線の gate を通らない（repository-wide/ADR-0604 (state-split-by-apply-role) 決定6）。入口は、組ごとに、ENI・instance・VPC endpoint・NAT gateway・peering・既定でない subnet・既定でない security group・main でない経路表を数え、どれかが在る組と、読み取りが揃わない組には書かない。消すのは既定の subnet・Internet Gateway・既定の VPC だけとする。書く直前に依存を読み直し、最後に読み戻して0件を確かめる。
3. `internal/regional-controls` は、集合のリージョンごとに既定の VPC を読み、0件のときだけ通す postcondition で plan を止める。読み取りの失敗と拒否も plan を止める。
4. 既定の VPC と既定の subnet の作成（`ec2:CreateDefaultVpc`・`ec2:CreateDefaultSubnet`）は、`deny-baseline-stop` の、主体の例外を持たない文で拒む（account-baseline/ADR-0201 (baseline-settings-changed-only-by-ci-apply)）。管理アカウントでは、決定3 の plan の検査で再出現を見つけるだけである。
5. CI の plan と apply の role には、決定3 の読み取りだけを与え、既定の VPC の削除の権限を与えない（deployment-identity/ADR-0201 (enumerated-permissions) 決定13）。

## 検討した代替案

### 案A: `aws_default_vpc` を `force_destroy = true` で取り込み、次の変更で宣言を外して消す

取り込みと削除を別々に全対象へ昇格し、CI の role に一時の削除の権限を配って回収することになる。宣言を外した後の再出現は別の検査が要る。

### 案B: `aws_default_vpc` を定常で宣言する

取り込みが通って差分が無くなれば、既定の VPC が在ることを受け入れる。

### 案C: 作成の拒否だけを持つ

既に在る既定の VPC が残る。

### 評価

| 評価軸 | 案A | 案B | 案C | 採用案 |
| --- | --- | --- | --- | --- |
| Security | 中（CI に一時の削除の権限） | 低（在ることを受け入れる） | 低（既存が残る） | 高 |
| Testability | 中 | 中 | 高 | 高（plan の検査） |
| Contract Clarity | 中 | 低 | 中 | 高 |
| Maintainability | 低（2回の昇格） | 中 | 高 | 中（一度だけの入口） |
| Scope Control | 中 | 中 | 高 | 高 |

評価軸の定義は repository-wide/ADR-0101 (architecture-principles) を参照する。

## 意図的に捨てるもの

- subnet を指定しない起動と、既定の VPC を前提にするサービスの既定の動き
- 消した既定の VPC と subnet の ID（作り直しても同じ ID には戻らない）

## 保証範囲

- 保証すること: 6つのアカウントの17リージョンの実 plan で、既定の VPC が在れば plan が落ちること。メンバーアカウントで、17リージョンのどれかに既定の VPC が残る間は、立ち上げを閉じる変更がリリース線の gate を通らないこと。メンバーの5つのアカウントで、CI の apply の role を含むすべての主体の既定の VPC と既定の subnet の作成を SCP が拒むこと（文の形まで）
- 保証しないこと: 管理アカウントで、root・break-glass・CI の role が既定の VPC を作り直すことを止めること。次の plan までの検出の遅れ。既定の subnet を暗黙に使う起動設定の移行。SCP の実際の拒否（EC2 の作成の Action は、応答から SCP の拒否と判定できないので打たない。判定できる手段を確かめたら実測に数える）。立ち上げを閉じた後に既定の VPC の残りに気づいたときの回復の経路（`bootstrapping` に戻すと `OrganizationAccountAccessRole` の統制まで開くので、通常の回復にしない）

## 検証方法

- Unit Test: `internal/regional-controls/tests/` が、mock の17リージョンすべてで既定の VPC が0件なら plan が通り、1つのリージョンで1件なら postcondition で落ちることを確かめる
- Policy Test: `deny-baseline-stop` に、主体の例外を持たない `ec2:CreateDefaultVpc`・`ec2:CreateDefaultSubnet` の Deny が在ることと、CI の plan・apply の role の既定の VPC の読み取りが17リージョンに限られ、削除の Action を持たないことを確かめる（`PLAN-ORG-*`、`PLAN-REGION-*`）
- 実 plan: 6つの workload root の CI の plan が、決定3 の検査を評価して通ること
- 初回の削除: 入口が、組ごとに依存を数えて書かない組を出し、消した組を読み戻して0件と記録すること（`docs/setup/account-baseline.md`）。メンバーでは、立ち上げの手順（`docs/setup/member-bootstrap.md`）の中で行う
- Unit Test（`scripts/aws/tf-local`）: 管理アカウントの identity root にそのメンバーを手放す `removed` block が在るとき、メンバーの identity root の plan の入口が、17リージョンのどれかの既定の VPC、読めないリージョン、読んだリージョンが17に足りないことで失敗すること

## 影響

- 1つのリージョンで既定の VPC が作り直されるか、読み取りの権限が欠けると、そのアカウントの workload root の plan が止まる
- CI の plan と apply の role に、17リージョンの既定の VPC の読み取りが増える
- 所有者の一度だけの書き込みが増える。メンバーでは、立ち上げの間に、そのアカウントの break-glass の role で打つ（organization-baseline/ADR-0101 決定9）
- メンバーアカウントの立ち上げの手順に、既定の VPC の削除が加わり、閉じる変更の plan の入口が17リージョンの既定の VPC を読む

## 見直し条件

- Security Hub か AWS SRA が、既定の VPC を残すことを勧める、か、既定の VPC の不在を見るコントロールを置いたとき
- AWS が、既定の VPC の作成を止める Organizations の policy（declarative policy の属性など）を出したとき
- 既定の VPC を前提にするサービスを、利用者が使う必要が出たとき

## 公式実装の参照

- 採用した知見: AWS Control Tower の Account Factory と landing zone が、新しいアカウントと管理アカウントの、統制するリージョンの既定の VPC を消すこと（Control Tower User Guide、2026-12-14）
- 採用した知見: AWS Control Tower のリージョンの拒否の control（GRREGIONDENY）が、アカウントの払い出しと統制の当て直しの実行の role（`AWSControlTowerExecution`）を、リージョンの拒否から外すこと（Control Tower Controls Reference、2026-12-22）。払い出しの間だけ、払い出しの主体を拒否から外す形を採る。既定の VPC を消す主体と、リージョンの拒否の control との順序は、文書に無い（Control Tower User Guide「Overview of AWS Control Tower and VPCs」「How AWS Control Tower works with roles」、2026-12-22）
- Security Hub の EC2 のコントロールは、既定の VPC の有無を見ない（EC2.9・EC2.15 が原因として挙げるだけ）
