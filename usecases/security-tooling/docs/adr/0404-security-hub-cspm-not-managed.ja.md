> このファイルは `0404-security-hub-cspm-not-managed.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# ADR-0404: Security Hub CSPM の標準と組織の構成を Terraform で持たず、委任管理者の指定だけを持つ

- Status: Accepted
- Date: 2026-12-19
- Scope: security-tooling
- Related: repository-wide/ADR-0204, repository-wide/ADR-0206, repository-wide/ADR-0207, repository-wide/ADR-0209, repository-wide/ADR-0601, organization-baseline/ADR-0101, security-tooling/ADR-0001, security-tooling/ADR-0201, security-tooling/ADR-0301

## Context

`organization-baseline` は、使うリージョンごとに security を Security Hub CSPM の委任管理者に指定する（security-tooling/ADR-0001 (security-account-delegated-admin)）。この指定は、security のアカウントの、そのリージョンで Security Hub CSPM を有効にする（Security Hub User Guide「Designating a delegated administrator」）。

Security Hub User Guide は、組織の管理に Security Hub CSPM の declarative policy を推奨し、central configuration を legacy とする。2つは排他である（同「Central configuration」）。AWS SRA の Security Tooling のアカウントの節は、"You MUST use the Security Hub CSPM central configuration feature from the delegated administrator account" とし、central configuration を使わないなら、アカウントとリージョンごとに構成することを MUST とする。2つが食い違うときは、repository-wide/ADR-0207 (default-value-policy) 決定3 により、User Guide に従う。

Security Hub CSPM は、security check の数、finding の取り込みの数、rule の評価の数で課金される。security check には AWS Config が要り、その構成項目は別に課金される。無料期間は30日で、有効にしたアカウントとリージョンの組ごとに付く。期間の中では、使い続けたときの月の費用の見積もりが出る（AWS Security Hub CSPM の料金の頁）。コンソールの Usage は、security check と finding の数と、無料期間の残りを、そのアカウントとリージョンの分だけ出す（Security Hub User Guide「Free trial」）。額は、資源の数と、有効にするアカウントとリージョンの数で決まり、このリポジトリを使う組織ごとに違う。

security-tooling/ADR-0301 (no-organization-config-rules) は、標準に在る規則（種類 A）を Config の組織のルールとして配らない。その評価は、Security Hub CSPM の標準が有効なところに限る（同 決定2）。

SCP `deny-detection-stop` の文 `DenySecurityHubChange`（security-tooling/ADR-0201 (detection-stop-denied-by-scp)）は、それが付いた OU のアカウントで、Security Hub CSPM の有効化（`EnableSecurityHub`）、標準を止めること（`BatchDisableStandards`）、control の変更、組織の設定と configuration policy の変更と解除を、security の CI の apply の role のほかに拒む。標準を有効にすること（`BatchEnableStandards`）、メンバーを足すこと（`CreateMembers`。Security Hub CSPM が無効な、管理アカウントのほかの組織のアカウントでは、Security Hub CSPM と既定の標準を有効にする）、product の finding の取り込みを有効にすること（`EnableImportFindingsForProduct`）も拒む。configuration policy を作って関連づけることは拒まない。SCP は管理アカウントに効かない（同 決定4）。

## Decision

1. Security Hub CSPM の標準・control・組織の設定（新しいアカウントでの自動の有効化）・central configuration の configuration policy・Organizations の Security Hub CSPM の policy・リージョンの集約を、Terraform で持たない。
2. 委任管理者の指定は、`organization-baseline` が持ったままにする。指定が security のアカウントで有効にした Security Hub CSPM の hub を、Terraform で取り込まない。
3. 組織への構成を Terraform に足す変更は、この ADR を改める。

## 検討した代替案

### 案A: Security Hub CSPM の declarative policy を `organization-baseline` から配る

Security Hub User Guide の推奨の方式である。有効にする標準と範囲を、このリポジトリが利用者の費用の判断の前に固定する。

### 案B: central configuration で、組織のアカウントと使うリージョンに標準を構成する

AWS SRA の MUST に従う。案A と同じく、費用を固定する。User Guide が legacy とする方式に依り、2つは排他であり、案A へ移るには central configuration をやめる必要がある（User Guide）。

### 案C: 委任管理者の指定も外す

security の hub も有効にならない。利用者が有効にするときの組織の入口が無くなる。検知の委任管理者を security に集める決定（security-tooling/ADR-0001）からも外れる。

### 評価

| 観点 | 採用案 | 案A | 案B | 案C |
| --- | --- | --- | --- | --- |
| 公式推奨との一致 | 外れる | 一致（User Guide） | 一致（SRA） | 外れる |
| 費用を利用者が決められる | できる | できない | できない | できる |
| 有効にするときの入口 | 指定が在る | — | — | 無い |

## 公式推奨からの逸脱

repository-wide/ADR-0207 (default-value-policy) 決定11 の記録。

- 外れる公式推奨: Security Hub User Guide の、Security Hub CSPM の declarative policy で組織を管理すること。AWS SRA の "You MUST use the Security Hub CSPM central configuration feature from the delegated administrator account" と、central configuration を使わないときにアカウントとリージョンごとに構成する MUST
- 外れる理由: 標準を常時有効にする費用は、資源の数とアカウント・リージョンの数で決まり、利用者ごとに違う。このリポジトリが、利用者の代わりにその費用を負うと決めることはできない
- ユースケース上の制約: 組織への構成をどの方式で持つかは、置き場（管理アカウントの `organization-baseline` か、委任管理者の security）と、その経路の CI の role と SCP の例外を一緒に決める（security-tooling/ADR-0201 決定2・4）。構成を持てば方式と範囲が固定され、利用者の費用の判断の前に決まる
- 影響: 下の「影響」の節
- 代替案: 「検討した代替案」の案A・案B
- 見直し条件: 末尾の節

<!-- sample:begin -->
## このリポジトリの運用（公式推奨からの逸脱）

この節は、このリポジトリの開発に使う組織にだけ当たる。決定1 のうち標準について、この節が決定1 に優先する。

1. security のアカウントの、使うリージョン（repository-wide/ADR-0209 (default-regions-for-regional-controls) 決定8）のそれぞれで、AWS Foundational Security Best Practices v1.0.0 と CIS AWS Foundations Benchmark v1.2.0 の購読を、このユースケースの内部の module が Terraform の resource として持つ。
2. 購読を置くのは、月に1回の点検の間だけとする。それ以外は購読を置かない。置く変更と外す変更は、それぞれ1つの Pull Request で、security の workload root の CI の apply が適用する。
3. 置くか外すかは、usecase の中の固定の値で持ち、このユースケースの入力にしない（repository-wide/ADR-0204 (no-generic-escape-hatch)）。
4. 購読を外す destroy は `BatchDisableStandards` を呼ぶ。呼ぶのは security の CI の apply の role で、`DenySecurityHubChange` の例外である（security-tooling/ADR-0201 決定2）。SCP は変えない。
5. CI の role の権限は deployment-identity/ADR-0201 (enumerated-permissions) 決定13 が、使うリージョンの外を拒む Deny は repository-wide/ADR-0209 決定4 が持つ。
6. hub、control、組織の設定、メンバーのアカウントの標準は、決定1 のとおり持たない。点検で評価されるのは、security のアカウントの資源だけである。

repository-wide/ADR-0207 決定11 の記録。

- 外れる推奨: このユースケースの README が利用者に勧める、資源を置いた後に標準を継続して有効にすること
- 外れる理由: この組織は開発と検証のための組織で、標準を常時有効にする費用を出さない。評価の結果は、月に1回の点検で読む
- ユースケース上の制約: security のアカウントで標準を止められる主体は、`DenySecurityHubChange` の例外の security の CI の apply の role だけである。SCP を変えずに止める経路を持つには、標準の購読を Terraform の resource で持ち、destroy で外す
- 影響
  - security: 点検の間のほかは、security のアカウントの control の評価が無い。種類 A の評価（security-tooling/ADR-0301 決定2）も、点検の間のほかは行われない。repository-wide/ADR-0601 (change-delivery-path) 決定23 の、Security Hub の ECS のコントロールによる事後の検出は、この組織では成り立たない。標準を購読するのは security のアカウントだけで、点検の間に限るので、ECS の資源を置くアカウントの control は評価されない。事後の検出は `check` block だけが残る。決定20 の一覧を使うユースケースを足す変更は、この組織での事後の検出を、この前提で確かめる
  - availability: 影響しない
  - cost: security check の課金は、購読を置いた間に限られる。Terraform の外で有効にした標準は、この値では止まらない（state に無い）
- 代替案
  - 購読を常時置く: 費用を常時出すことになる
  - SCP に人の経路の例外を足し、人がコンソールで標準を止めて戻す: 検知を止める操作の拒否に穴を開ける（security-tooling/ADR-0201 案D と同じ理由で採らない）
  - Terraform の外で、点検のたびに例外の role の資格情報で止める: CI の apply の外で例外の role を使うことになる（repository-wide/ADR-0601）
- 見直し条件
  - 月に1回の点検をやめるとき
  - 標準を常時有効にする費用を出すと決めたとき
  - 組織への構成を Terraform に足すとき（決定3）
  - 決定20 の一覧（repository-wide/ADR-0601）を使うユースケースを足すとき

保証すること: 置く値で、内部の module が使うリージョンごとに2つの標準の購読を持ち、外す値で購読を1つも持たないこと（内部の module と、このユースケースの Unit Test。mock）。

保証しないこと: 点検の後に購読を外す変更が入ること（運用であり、検査は無い）。外した後に、標準が実際に止まったこと（人が `get-enabled-standards` を読んで確かめる）。点検の間に、security の資源のすべてが評価を終えること。
<!-- sample:end -->

## 意図的に捨てるもの

- 組織のアカウントが、利用者の決定の前から標準の control で評価されること
- 標準と control の状態を plan で見ること

## 保証範囲

- 保証すること: Organizations の policy の種類に、Security Hub CSPM の policy が無いこと（下の検証方法）
- 保証しないこと: Terraform の宣言に、委任管理者の指定のほかの Security Hub CSPM の resource が無いこと（下の検証方法のとおり、見る検査が無い）
- 保証しないこと: どの標準と control が、組織のどのアカウントとリージョンで有効か、finding が人に知らされること、費用の額

## 検証方法

- Organizations の Security Hub CSPM の policy は、Policy Test の `PLAN-ORG-00`（policy の種類を SCP・RCP・EC2 の declarative policy・Inspector の policy・GuardDuty の policy に限る）と、organization-baseline の Unit Test の、組織で有効な policy の型の完全一致が拒む。型を足す変更は、この ADR の変更を伴う
<!-- sample:replace-begin -->
- Security Hub CSPM の resource を木の全体で拒む検査は無い。HCL の規則 `IC010` は、分類の宣言（`conftest/hcl/infra_code/decl.json`）に無い型を拒む。分類の宣言は、Security Hub の型として `aws_securityhub_organization_admin_account` と `aws_securityhub_standards_subscription` を持つ。標準の購読を足す変更は `IC010` では拒まれない。購読が宣言に無いことを見る検査は無い
<!-- sample:replace-with -->
<!-- = - No check rejects Security Hub CSPM resources across the whole tree. The HCL rule `IC010` rejects types not in the classification declaration (`conftest/hcl/infra_code/decl.json`). The classification declaration holds only `aws_securityhub_organization_admin_account` as a Security Hub type, so a change that adds a standards subscription is rejected by `IC010` and comes with a change to the classification declaration -->
<!-- sample:replace-end -->
- 実環境で有効な標準と control は、見ない

## 影響

- security: 利用者が標準を有効にするまで、標準が有効でないアカウントとリージョンでは、種類 A の評価（security-tooling/ADR-0301 決定2）は行われない。repository-wide/ADR-0601 (change-delivery-path) 決定23 の、Security Hub の ECS のコントロールによる事後の検出も、標準が有効なところでだけ成り立つ。有効にした後も、標準と control の状態は plan に現れない
- availability: 影響しない
- cost: このリポジトリは、組織の標準を有効にしない。security のアカウントの Security Hub CSPM は、委任管理者の指定が有効にしたまま残る。そこで有効な標準は `get-enabled-standards` で、security check の数と無料期間の残りはコンソールの Usage で、アカウントとリージョンごとに読む
- `DenySecurityHubChange`（security-tooling/ADR-0201）が付いた OU のアカウントでは、標準を止めること、control の変更、組織の設定と configuration policy の変更と解除が、security の CI の apply の role のほかに拒まれる。人がコンソールで標準を止める運用は、そこでは成り立たない。構成を Terraform に足す変更は、置き場に応じて、その経路の role と SCP の例外を確かめる
- security-tooling/ADR-0301 の見直し条件「Security Hub CSPM を置かないと決めたとき」には当たらない。この ADR は、置くかを利用者に委ねる
- security-tooling/ADR-0201 の影響の節は、Security Hub の方式に central configuration か declarative policy を前提にする。方式を決めないこの ADR は、ADR-0201 の見直し条件「Security Hub の設定の方式を決めたとき」には当たらない。方式を決める変更（決定3）が、ADR-0201 を見直す
- repository-wide/ADR-0209 の Config.1 の扱い（Security Hub を使うリージョンに Config を置く）は変わらない

## 見直し条件

- 利用者が、組織で標準を有効にすると決めたとき（案A か案B を採る）
- AWS SRA が declarative policy を記述したとき、または User Guide が central configuration を廃止したとき
- security-tooling/ADR-0201 の Security Hub の文を、人の経路の例外を足す形に改めたとき
