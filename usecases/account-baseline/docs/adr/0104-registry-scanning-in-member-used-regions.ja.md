> このファイルは `0104-registry-scanning-in-member-used-regions.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# ADR-0104: ECR の registry のスキャンの設定を、管理アカウントの外の使うリージョンに、ENHANCED・継続スキャン・全 repository で置く

- Status: Accepted
- Date: 2026-12-10
- Scope: account-baseline
- Related: repository-wide/ADR-0207, repository-wide/ADR-0209, repository-wide/ADR-0401, account-baseline/ADR-0001, account-baseline/ADR-0101, account-baseline/ADR-0201, security-tooling/ADR-0401, image-registry/ADR-0301, deployment-identity/ADR-0201

## Context

ECR の registry のスキャンの設定は、アカウント×リージョンに1つである。持ち主は account-baseline である（image-registry/ADR-0301 決定1）。

Inspector の ECR のスキャンは、Organizations の Inspector の policy で、管理アカウントの外のメンバーのアカウントの使うリージョンで有効にする（security-tooling/ADR-0401）。Amazon Inspector User Guide は、有効化が「you change the scanning configuration setting for your private registry from basic scanning to enhanced scanning」と書き、頻度と filter については「the configuration settings for basic scanning versus continuous scanning can only be modified in Amazon ECR」と書く。有効化がどの規則を書くかは、公式の文書に無い。ECR User Guide は、規則を渡さない ENHANCED の設定を「continuous scanning for all repositories」とする。filter に当たらない repository はスキャンされない。

メンバーのアカウントの2つのリージョンでは、有効化の後に ENHANCED・継続スキャン・filter `*` の規則1つが在った（2026-12-10 の読み取り）。

Provider の `aws_ecr_registry_scanning_configuration` は、作成と更新で設定を PUT し、削除で BASIC・規則なしを PUT する。

## Decision

1. ECR の registry のスキャンの設定を `scan_type = "ENHANCED"` とし、規則を1つ置く。`scan_frequency = "CONTINUOUS_SCAN"`、filter は `*`（WILDCARD）とする。
   このリポジトリの開発に使う組織では、Inspector を止める間は `scan_type` を `BASIC` にする（「このリポジトリの運用」）。規則は変えない。 <!-- sample:line -->
2. 置くのは、管理アカウントの外の5つのアカウントの、使うリージョン（`modules/default-regions` の `used_by_partition`）とする。Inspector が有効な範囲と同じである。
3. 既に在る設定を import しない。最初の apply は、宣言の値を PUT する。PUT の前の値は plan に出ないので、昇格の直前に、所有者が5つのアカウントの今の値を読む（`make setup-organization-baseline-inspector-member-status`）。宣言と違うアカウントが在れば、昇格を止める。違う値を宣言の値に揃えることは、取り込みではなく変更として、別に承認を得る。
4. Inspector の有効化は持たない（account-baseline/ADR-0001 決定3）。新しいメンバーのアカウントでは、Inspector の ECR のスキャンが有効になった後に workload root を apply する。
5. この設定の変更は、CI の apply の role に限る（account-baseline/ADR-0201 の `deny-baseline-stop`）。

## 検討した代替案

### 案A: env の root の `import` block で、既に在る設定を引き取る

前の値が plan に出る。ただし env の root の `import` は bootstrap の段2 とアカウント間の所有の移転に限られ（repository-wide/ADR-0202 決定7）、その改定が要る。リージョンを伴う import の ID の形は確かめていない。import だけで変更が無いことを機械で判定する道具も要る。完成した後の木は本決定と同じ宣言になる。

### 案B: 6つのアカウントの、既定で有効な17のリージョンに置く

管理アカウントと、使うリージョンの外では Inspector が有効でない。そこへ ENHANCED を PUT したときの振る舞いは、公式の文書に無い。費用の掛かる検知を使うリージョンに置く決定（repository-wide/ADR-0209 決定1・8）と、管理アカウントを Inspector の範囲から外す決定（security-tooling/ADR-0401 決定6）に合わない。

### 案C: 設定を持たず、Inspector の有効化と ECR の既定に任せる

頻度と filter を宣言しない。filter を狭める変更も、BASIC に戻る変更も、plan に出ない。

### 案D: 設定を持たず、SCP で `ecr:PutRegistryScanningConfiguration` を例外なしに拒む

値を宣言しないまま凍る。ずれた値を CI でも直せない。Inspector の有効化の書き手が SCP の対象なら、有効化も止まる（確かめていない）。

### 値の代替案

- filter を `<project>-<env>/*` にする: 持ち主はアカウントの単位で、ECR の既定と同じ `*` が Inspector の書く値と衝突しない
- `SCAN_ON_PUSH` の規則を併せて置く: 同じ repository に当たれば継続スキャンが勝つ（ECR User Guide）ので、要らない

### 評価

| 評価軸 | 案A | 案B | 案C | 案D | 採用案 |
| --- | --- | --- | --- | --- | --- |
| Security | 高 | 中（範囲の外の振る舞いが不明） | 低 | 中 | 高 |
| Testability | 中（import の判定の道具が要る） | 中 | 低 | 低 | 高 |
| Contract Clarity | 中 | 低 | 低 | 低 | 高 |
| Maintainability | 低（import の残り） | 中 | 高 | 中 | 高 |
| Scope Control | 低（repository-wide の ADR を広げる） | 低 | 高 | 中 | 高 |

評価軸の定義は repository-wide/ADR-0101 (architecture-principles) を参照する。

## 意図的に捨てるもの

- 最初の apply の前の値を plan で見ること（所有者の読み取りで代える）
- 管理アカウントと、使うリージョンの外の registry のスキャンの設定

## 保証範囲

- 保証すること: reference と5つのアカウントの workload root の plan で、この設定が使うリージョンのそれぞれにちょうど1つ在り、値が決定1 のとおりであること。BASIC への変更、規則の欠け、頻度と filter を変える変更、削除と置換を、plan の Policy が止めること。宣言と実際の値のずれが plan に出ること
  - このリポジトリの開発に使う組織では、Inspector を止める間は、`ENHANCED` の代わりに `BASIC` であること（「このリポジトリの運用」） <!-- sample:line -->
- 保証しないこと: repository が実際に継続スキャンされること。CI の apply の role が、値を変える PUT を通せること（最初の apply で分かるのは、同じ値の PUT が通ることまで）。所有者の読み取りから PUT までの間に変わった値（最初の apply が黙って宣言の値に揃える）。Inspector を無効にしてから有効にし直した後の値。組織の policy の下で、メンバーの主体が filter を狭められるか。Inspector の有効化の書き手が SCP の対象でないこと

## 検証方法

- Unit Test: `internal/registry-scanning/tests/` が、リージョンごとに1つ、値、空の集合の拒否を、`tests/contract.tftest.hcl` が、env ごとの件数（admin は0、ほかは使うリージョンの数）と、既定でない home のリージョンで集合が追うことを確かめる
- Policy Test（`make tf-policy`）: `PLAN-RSC-*` が、reference と5つのアカウントの workload root の plan で、使うリージョンのそれぞれにちょうど1つ在ること（0件、欠け、余りで落ちる）と、値を見る。見る属性が無いか unknown なら落ちる。`PLAN-STATE-*` が削除と置換を止める。`PLAN-ORG-09` が `deny-baseline-stop` の拒む Action に `ecr:PutRegistryScanningConfiguration` が在ることを見る
- drift 0: 各アカウントの最初の apply の後に走った plan に、この設定の差分が無いこと。定期の plan（`terraform-drift.yaml`）で見る

## 影響

- 5つのアカウントの workload root の apply の role に、この設定の読み書きが要る（deployment-identity/ADR-0201 決定13）
- CI の egress の class `aws-baseline` に、使うリージョンの ECR の API の宛先が加わる。宛先は class の単位なので、管理アカウントの workload の job にも開く
- 設定の削除は、同じ `ecr:PutRegistryScanningConfiguration` で BASIC に戻す。apply の role の権限では、作成と削除を分けられない

<!-- sample:begin -->
## このリポジトリの運用

この節は、このリポジトリの開発に使う組織にだけ当たる。security-tooling/ADR-0401 の「このリポジトリの運用（公式推奨からの逸脱）」が Inspector を止める間、Inspector は ECR の registry のスキャンの設定を `BASIC` に変え、規則（`CONTINUOUS_SCAN`・`*`・`WILDCARD`）は残す（2026-12-20 の読み取り。5つのアカウントの使うリージョンのすべて）。決定1 の宣言のままでは、各アカウントの plan に `BASIC` から `ENHANCED` への変更が出る。

1. `internal/registry-scanning/main.tf` の `inspector_on`（bool の literal）が `false` の間は、`scan_type = "BASIC"` を宣言する。規則は決定1 のまま。値は organization-baseline の `inspector_on` と同じにする。
2. 止めるときは、管理アカウントの identity root（Inspector の policy）を先に、5つのアカウントの workload root を後に当てる。後の apply は、Inspector が書いた値と宣言が一致するので PUT しない。
3. 戻すときも、管理アカウントの identity root を先に、5つのアカウントの workload root を後に当てる。Inspector が `ENHANCED` に戻さなかったアカウントでは、後の apply が `ENHANCED` を PUT する。
4. 新しいメンバーのアカウントの workload root の最初の apply は、点検の間に行う（security-tooling/ADR-0401 の同じ節）。

保証すること: `scan_type` が `inspector_on` の値と一致し、account-baseline と organization-baseline の `inspector_on` が同じ値であること（`internal/registry-scanning/tests/`）。`PLAN-RSC-02` が、使うリージョンのすべてで同じ `scan_type`（`ENHANCED` か `BASIC`）と決定1 の規則を受けること。

保証しないこと: `BASIC` と `CONTINUOUS_SCAN` の組を ECR の API が PUT で受けること（ECR API Reference の RegistryScanningRule は、`BASIC` の頻度を `SCAN_ON_PUSH` とする。今の値は Inspector が書いたもので、宣言と一致する間は PUT しない）。止める順と戻す順を逆にした apply が通ること。戻した後に Inspector が `ENHANCED` に戻すこと。
<!-- sample:end -->

## 見直し条件

- Inspector の有効化が書く規則の値が、公式の文書に載ったとき（決定3 の読み取りが要らなくなるか、値が変わる）
- Inspector の範囲（アカウントかリージョン）が変わったとき
- ECR が repository 単位のスキャンの設定を廃止したとき（image-registry/ADR-0301 の見直しと合わせる）
