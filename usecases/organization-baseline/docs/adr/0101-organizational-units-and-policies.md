# ADR-0101: OU の木と、SCP・RCP・declarative policy・有効化の policy の中身と付け先を内部で固定する

- Status: Accepted
- Date: 2026-11-19
- Scope: organization-baseline
- Related: repository-wide/ADR-0204, repository-wide/ADR-0207, repository-wide/ADR-0209, repository-wide/ADR-0301, repository-wide/ADR-0402, repository-wide/ADR-0602, repository-wide/ADR-0702, organization-baseline/ADR-0001, organization-baseline/ADR-0201, organization-baseline/ADR-0202, organization-baseline/ADR-0204, account-baseline/ADR-0201, security-tooling/ADR-0401, security-tooling/ADR-0402

## Context

OU は SCP・RCP・declarative policy を付ける単位であり、どのアカウントにどの禁止を掛けるかで分ける。AWS の whitepaper「Organizing Your AWS Environment Using Multiple Accounts」は Security・Infrastructure・Workloads（Prod・NonProd）・Sandbox・Policy Staging・Suspended などの OU を挙げ、要るものだけを作ればよいとする。SRA のチェックリストは Infrastructure の OU を MUST とし、Well-Architected（2026-11-16 の版）の FND02-BP06 は SCP と RCP でデータ境界を作ること、FND02-BP01・FND01-BP01 はメンバーの root と検知の停止を SCP で縛ることを勧める。

SCP と RCP は管理アカウントに効かない。SCP はメンバーの root にも効き、service-linked role には効かない。root に付けた policy はすべてのアカウントに効くので、AWS は新しい policy を root に付ける前に小さな範囲で試すことを勧める。

## Decision

1. OU の木を内部で固定する。Root の直下に Security・Workloads、Workloads の下に Prod・NonProd を置く。管理アカウントは OU に入れない。
2. policy の中身と付け先は内部で生成し、入力にしない（repository-wide/ADR-0204 (no-generic-escape-hatch) 決定1、repository-wide/ADR-0301 決定6）。`FullAWSAccess` と `RCPFullAWSAccess` に触らない（deny-list の方式）。
3. Root に付ける policy は、組織からの離脱とアカウントの閉鎖の拒否（`deny-leave-and-close`）だけとする。AWS が API で作った組織には付かない既定の統制と同じ文である。
4. 新しい policy は、Unit Test と Policy Test と plan で文書と付け先を確かめ、付け先へ直に付ける。付ける前に実環境で効き目を試す OU とアカウントを置かない（公式推奨からの逸脱）。付けた後は、止めてはならない経路が止まらないことを、付け先か文を変えた apply の後に走った各 env の CI の plan と apply の成功で確かめる。拒否そのものは確かめない（決定11）。有効化の policy（決定13・14）は、付けた後に、範囲のアカウントの実効の policy とサービスの側の状態が宣言どおりであることを読み取りで確かめる。確かめるのはその時点の状態で、policy が状態を変えたことではない。RCP は、付けた直後に読み取りで確かめ、付け先を変える変更を他の変更と同じ昇格に混ぜない。混ぜると、RCP が止めた到達と他の変更が壊した到達を見分けられない。`deny-detection-stop` は本体だけを置き、どこにも付けない。付けるのは、security の CI の apply の例外が効くことを確かめる手順を持つ別の変更とする（security-tooling/ADR-0201 (detection-stop-denied-by-scp) 決定7）。
5. SCP の一覧と付け先を次とする。

   | policy | 拒むもの | 付け先 |
   | --- | --- | --- |
   | `deny-leave-and-close` | 組織からの離脱、アカウントの閉鎖 | Root |
   | `deny-bootstrap-role` | `OrganizationAccountAccessRole` のすべての要求 | 立ち上げの中でない各メンバーアカウント |
   | `deny-state-write` | メンバーの state Bucket の object の書き込み。CI の apply 系と lock の解除の role と break-glass の role を除く（repository-wide/ADR-0602 決定11） | Security・Workloads |
   | `protect-governance-roles` | break-glass の role の変更。StackSets の実行の role（`stacksets-exec-*`）を除く（organization-baseline/ADR-0202）。IAM Identity Center の role（path `/aws-reserved/sso.amazonaws.com/`）と SAML provider（`saml-provider/AWSSSO_*`）の書き込み。例外を置かない | Security・Workloads |
   | `deny-root-user` | `aws:AssumedRoot` の無い root の要求 | Security・Workloads |
   | `deny-iam-user` | IAM user と長期の資格情報の作成 | Security・Workloads |
   | `deny-detection-stop` | 組織の検知を止める操作と隠す操作（組織の trail の停止・削除・変更、その CloudWatch Logs への配送の Log Group・鍵・alarm・role の変更、GuardDuty・Inspector・Macie・Security Hub・Config の集約の有効化・無効化・メンバーの外し・組織の設定・抑止の規則の変更、GuardDuty の通知の rule・通知の経路を見る alarm・dead-letter queue とその鍵の変更）。security の CI の apply の role を除く（trail の停止と削除は除かない。dead-letter queue の文は `sts:AssumeRoot` の root のセッションも除く） | なし（決定4） |
   | `deny-baseline-stop` | account-baseline のアカウント単位の安全側の設定の停止と変更（Config の recorder と delivery channel の停止と削除、Access Analyzer の analyzer の削除、EBS の既定の暗号化の無効化、アカウントの Public Access Block・VPC Block Public Access・EMR の block public access・SSM の設定・account alias の変更）。各アカウントの CI の apply の role を除く（account-baseline/ADR-0201 決定2） | Security・Workloads |
   | `protect-log-vault` | log-archive の証跡の保管庫（audit-evidence）の Bucket・鍵と alias・CloudWatch Logs の配送と Log Group・alarm・複製の role の変更と、ops-migrate の記録（ops-ledger）の Bucket・鍵と alias・CloudWatch Logs の配送と Log Group の変更。log-archive の CI の apply の role を除く（保管庫の Bucket の inventory の設定は Batch Replication の role も除く）。中身は audit-evidence/ADR-0105 と ops-ledger/ADR-0105 が持つ | Security |
   | `deny-enable-region` | opt-in のリージョンの有効化（account:EnableRegion）と、使うリージョン（repository-wide/ADR-0209）の外への要求。後者は、決定12 の `NotAction` の Action（AWS の例の一覧と `chatbot:*`）と、メンバーの env の CI の plan・apply の role（その env のアカウントの ID で限る）と、立ち上げの中のメンバーアカウントの break-glass の role（そのアカウントの ID で限る。決定9）と、`sts:AssumeRoot` の特権のセッションを除く | Security・Workloads |
   | `data-perimeter-prod-resources` | Prod の OU に在る resource への操作（role の引き受けを含む） | NonProd |

   IAM Identity Center の role と SAML provider の文は、出力の鍵の Key Policy が読み手を permission set の role の名前の pattern で名指すので（state-backend/ADR-0201 決定10）、その pattern に当たる role と、その role の信頼が指す SAML provider を、メンバーの主体に作らせず書き換えさせないためのものである。メンバーで Identity Center がそれらを置くのは service-linked role で、SCP を受けない。Action は、ほかの文と同じ書き込みの動詞（`iam:Attach*`・`Create*`・`Delete*`・`Detach*`・`PassRole`・`Put*`・`Tag*`・`Untag*`・`Update*`）に限り、`*` にしない。`*` は role の ARN を Resource に持つ引き受けの Action まで含むからである。

   アカウント単位の安全側の設定の停止の拒否と、opt-in のリージョンの有効化の拒否（Security・Workloads）の中身は `account-baseline` が決める。使うリージョンの集合と、その外への要求を拒むことは repository-wide/ADR-0209 が決め、この usecase が文の形を決める。組織の検知（組織の trail とその CloudWatch Logs への配送、GuardDuty とその通知、Inspector、Security Hub、Config の集約）を止める操作と有効にする操作の拒否（`deny-detection-stop`）の中身は `security-tooling` が決める。監査ログの保管庫と鍵を守る拒否（Security）の中身は `audit-evidence` が決める。この usecase はそれらを付ける。

6. RCP の一覧と付け先を次とする。どちらも S3・KMS・Secrets Manager の resource と role の引き受け（`sts:AssumeRole`）を対象とし、AWS のサービスの主体（`aws:PrincipalIsAWSService`）を外す。Web Identity と SAML の引き受けは対象にしない。GitHub の OIDC と Identity Center の到達がそれを使う。

   | policy | 拒むもの | 付け先 |
   | --- | --- | --- |
   | `data-perimeter-org-principals` | 組織の外の主体 | Security・Workloads |
   | `data-perimeter-prod-principals` | Prod の OU の外の主体。role の引き受けだけは管理アカウントの主体に開ける | Prod |

7. EC2 の declarative policy（`ec2-defaults`）で、serial console の無効、AMI の公開共有の新規の拒否（`block_new_sharing`）、EBS snapshot の公開の拒否（`block_all_sharing`）、IMDSv2 の強制（`http_tokens = required`、hop の上限 2、`http_tokens_enforced = enabled`）を固定する。VPC Block Public Access、許す AMI、VPC の暗号化の制御、費用の配分は付けない。付け先は Security・Workloads で、付ける前に人が account status report で影響を見る。ただし、新しい組織の立ち上げで作るアカウントは resource を持たないので、付けた後に report を取り、その後に `ec2-defaults` の値か付け先を変える変更の前の確かめに使う。付け先へは、段階に分けて付けてよい。
8. `deny-root-user` は、IAM の条件キーの文書が示す形（`ArnLike aws:PrincipalArn = arn:aws:iam::*:root` と `Null aws:AssumedRoot = true`）で書く。`sts:AssumeRoot` の特権のセッションは break-glass が使えないときの回復の経路（repository-wide/ADR-0301 決定19）であり、どの SCP も、その task policy（S3UnlockBucketPolicy・SQSUnlockQueuePolicy）の Action を root のセッションに拒まない。
9. break-glass の role を SCP の例外にするのは、`deny-state-write` と、立ち上げの中のメンバーアカウントでの決定12 の使うリージョンの外への要求の拒否だけとする（repository-wide/ADR-0301 決定19）。立ち上げの中のアカウントは、管理アカウントの identity root が organization-baseline に渡す `bootstrapping` に在るアカウントである。後者は、立ち上げの手順の既定の VPC の削除（account-baseline/ADR-0105 決定2）が、そのアカウントの使うリージョンの外で書くためである。例外は、名前とそのアカウントの ID の両方で限り、立ち上げを閉じる変更（`bootstrapping` から外す）で外れる。
   v1.0.0 までは、決定12 の使うリージョンの外への要求の拒否でも、メンバーの env の break-glass の role を例外にする。所有者が手元から行うメンバーの workload root の plan・apply と、VPC Block Public Access の取り込み直し（`docs/setup/account-baseline.md` の 3.3）が、既定で有効な全リージョンの統制を break-glass の role で読み、既定の VPC の初回の削除（account-baseline/ADR-0105 決定2）が全リージョンで書くためである。例外は、名前とその env のアカウントの ID の両方で限る。 <!-- v1.0.0 で削除: #141 -->
10. `deny-state-write` の例外は、メンバーの env（security・log-archive・dev・stg・prd）ごとの CI の apply 系と lock の解除の role の名前を、env を固定して名指す。名前の一部だけが一致する role を例外にしない。立ち上げの構成物の state は管理アカウントの state Bucket に置き（repository-wide/ADR-0604 決定6）、メンバーの state Bucket の object を初めて書くのは、取り込みの CI の apply-identity の role である。立ち上げで `OrganizationAccountAccessRole` が作るのは Bucket とその設定で、その object の書き込みは state Bucket の Bucket Policy の `DenyObjectWriteByOthers`（`modules/s3`）が拒み、`plan.state_backend_write_deny` がその形を見る。そのため `deny-state-write` は立ち上げを待たずに付け先へ付け、作ったアカウントには、そのアカウントが付け先の OU に置かれた時から効く。
11. SCP と RCP が実際に要求を拒むことを、実環境で試さない。拒まれる要求を打つ入口を置かない。試せる主体は、守る env のアカウントの break-glass の role だけで、拒まれなければ検知や安全側の設定を実際に変える要求を、そのアカウントで打つことになるからである。文書の形は Unit Test と Policy Test が見る。止めてはならない経路が止まらないことは、決定4 のとおり各 env の CI の plan と apply の成功で見る。差分の無い apply の成功は、例外の経路が通った証拠にしない。
12. 使うリージョンの外への要求の拒否は、AWS の例の SCP（aws-samples/service-control-policy-examples の「Deny access to AWS based on the requested AWS Region」）の形で書く。`Effect` は Deny、`NotAction` は例の一覧に `chatbot:*` を足したもの、`Resource` は `"*"`、条件は `StringNotEquals aws:RequestedRegion`（使うリージョン）と `ArnNotLike aws:PrincipalArn`（例外）に、決定8 のための `Null aws:AssumedRoot = "true"` を足す。例外は、既定で有効な全リージョンの統制を読み書きするメンバーの env の CI の plan・apply の role と、立ち上げの中のメンバーアカウントの break-glass の role（決定9）で、どちらも名前とそのアカウントの ID の両方で限る。立ち上げの中でないアカウントの break-glass の role は例外にしない。
    `chatbot:*` は、通知の宛先（ops-notification）の Amazon Q Developer in chat applications（旧 AWS Chatbot）である。Chatbot は global のサービスで、その文書（Administrator Guide「Getting started」）は、リージョンへの到達を拒む policy に global の Chatbot への到達を許すよう求める。AWS Control Tower のリージョンの拒否の control（GRREGIONDENY）も `chatbot:*` を `NotAction` に持つ。例の README は、一覧を組織が使う global のサービスに置き換えるよう述べる。Slack の workspace の認可はコンソールでしかできず、人の主体が使うリージョンの外の Chatbot の API に届く必要がある。Chatbot の Action を打てるかは、IAM の Allow が決める。
    v1.0.0 までは、メンバーの env の break-glass の role を例外に足す（決定9 の但し書き）。 <!-- v1.0.0 で削除: #141 -->
13. Amazon Inspector の有効化の policy（`inspector-scans`）で、Inspector の scan を有効にする。有効にする scan type と、scan type ごとのリージョンは security-tooling/ADR-0401 が決め、この ADR は再掲しない。リージョンは repository-wide/ADR-0209 決定8 の使うリージョンの内に限る。`disable_in_regions` は空とし、`ALL_SUPPORTED` と、子の policy の演算子の制限（`@@operators_allowed_for_child_policies`）は使わない。付け先は Security・Workloads とする。付けは Inspector の委任管理者の指定の後に行う。管理アカウントには付けない。
    このリポジトリの開発に使う組織では、月に1回の点検の間のほかは、`enable_in_regions` を空にし、security-tooling/ADR-0401 が有効にするリージョンを `disable_in_regions` に書く（security-tooling/ADR-0401 の「このリポジトリの運用（公式推奨からの逸脱）」）。付け先と、`ALL_SUPPORTED` と演算子の制限を使わないことは変えない。 <!-- sample:line -->
14. Amazon GuardDuty の有効化の policy（`guardduty-enablement`）で、GuardDuty と保護プランを有効にする。有効にする保護プランとリージョンは security-tooling/ADR-0402 が決め、この ADR は再掲しない。リージョンは repository-wide/ADR-0209 決定8 の使うリージョンの内に限り、リージョンごとのブロックで書き、`default` のブロックを置かない。`disabled` と、子の policy の演算子の制限（`@@operators_allowed_for_child_policies`）は使わない。付け先は Security・Workloads とする。管理アカウントには直に付け、付ける前に、管理アカウントに GuardDuty の service-linked role を同じ root で置く（role が無ければ、policy は管理アカウントで GuardDuty を有効にしない）。付けは GuardDuty の委任管理者の指定の後に行う。
    このリポジトリの開発に使う組織では、値に `disabled` だけを使い、`enabled` を使わない（security-tooling/ADR-0402 の「このリポジトリの運用（公式推奨からの逸脱）」）。付け先と、`default` のブロックと演算子の制限を使わないことは変えない。 <!-- sample:line -->

## 公式推奨からの逸脱

repository-wide/ADR-0207 (default-value-policy) 決定11 の記録。

- 外れる公式推奨: AWS の例の SCP「Deny access to AWS based on the requested AWS Region」の条件の形
- 外れる理由: 例の条件は `sts:AssumeRoot` の特権のセッションも拒み、使うリージョンの外で回復の Action（決定8）を拒む。`Null aws:AssumedRoot = "true"` を足して外す
- ユースケース上の制約: どの SCP も回復の Action を root のセッションに拒まない（決定8）
- 影響
  - security: root のセッションは、使うリージョンの外でも、task policy が許す Action だけを打てる
  - availability: 変わらない
  - cost: 変わらない
- 代替案: 例の条件のまま（決定8 を破る）
- 見直し条件: AWS が、AssumeRoot のセッションを SCP の評価で別に扱うと文書にしたとき

次は、新しい policy を付ける前に試す範囲（決定4・11）の記録である。

- 外れる公式推奨: 新しい policy を、試し用の OU（Policy Staging）に置いた少数のアカウントで試してから広げること（Context の whitepaper の Policy Staging の OU と、小さな範囲で試す AWS の推奨）
- 外れる理由: 試し用のアカウントを持たない。試しの器にできるのは守る env のアカウントだけで、拒まれなければ検知や安全側の設定を実際に変える要求を、そこで打つことになる
- ユースケース上の制約: policy は内部で生成し（決定2）、文書と付け先は Unit Test と Policy Test が固定する。付けた後に止まった経路は、各 env の CI の plan と apply の失敗で現れる
- 影響
  - security: 文の誤りで拒むべき要求を拒まないとき、付けた後も気づかない（保証しないこと）
  - availability: 誤った SCP は、付け先のすべてのアカウントの正規の経路を止めうる。止まれば CI の失敗で気づき、外す変更を昇格する
  - cost: 試し用のアカウントの費用が無い
- 代替案
  - dev のアカウントを試し用の OU へ移して試す: その間 dev の apply と ops-migrate の受け入れを止め、検知を止める要求を dev で打つ
  - 試し専用のアカウントを置く: アカウントと、その中の CI の経路の費用と運用が増える
- 見直し条件: 試し専用のアカウントを置くと決めたとき

`NotAction` の一覧は、例の一覧に `chatbot:*` を足したもので、`config:*`・`kms:*`・`sts:*` を含む。例がそれらを外す理由は原文に無い。`chatbot:*` を足すことは、例の README が求める置き換えであり、Chatbot の文書の求めと Control Tower の control の一覧に従うので、公式推奨からの逸脱として記録しない（決定12）。

決定13 は、使うリージョンの一部だけに書く scan type を持ちうる。repository-wide/ADR-0209 (default-regions-for-regional-controls) 決定7 が、この usecase の ADR に、repository-wide/ADR-0207 (default-value-policy) 決定11 の形の記録を求める。AWS の公式推奨（AWS Security Reference Architecture の checklist の Lambda code scanning の行）から外れる分の記録は、security-tooling/ADR-0401 の「公式推奨からの逸脱」が持つ。

- 外れるもの: repository-wide/ADR-0209 決定1 の規則（費用の掛かる検知を、使うリージョンのすべてに置く）。`inspector-scans` は、Lambda code scanning を、使うリージョンのうち Inspector が提供するものだけに書く。provider のリージョンが提供の無いリージョンのときに当たる。どのリージョンかは security-tooling/ADR-0401 決定2 が持つ
- 外れる理由: Inspector が、提供の無いリージョンで Lambda code scanning を提供しない（security-tooling/ADR-0401 の Context）
- ユースケース上の制約: このユースケースは policy のリージョンを使うリージョンに固定し、利用者がリージョンを足し引きする口を持たない（決定2）。提供されないリージョンを policy に書いたときの動きを AWS の文書は述べず、実環境では試さない（壊す向きの試しになる）。提供されるリージョンだけに書くほかに、使うリージョンの全部へ置く形が無い
- 影響
  - security: 提供の無いリージョンでは、Lambda の関数のコードを Inspector が走査しない（依存パッケージは、Lambda standard scanning が使うリージョンのすべてで見る）
  - availability: 影響なし
  - cost: 提供の無いリージョンの分の課金は生じない
- 代替案
  - 提供の無いリージョンも一覧に書く: 動きが文書に無く、試さない
  - Lambda code scanning をどのリージョンにも書かない: 集合の一部だけに書く scan type は無くなるが、提供の在るリージョンでの検出を捨てる（security-tooling/ADR-0401 の案D）
  - 提供の無いリージョンで Lambda の利用を拒む統制: このリポジトリの範囲に無い
- 見直し条件: Inspector が Lambda code scanning を、提供の無いリージョンで提供したとき（末尾の「見直し条件」の節）

## 検討した代替案

### 案A: Infrastructure の OU を作る（SRA のチェックリストの形）

共有のネットワークや ECR を置く専用のアカウントが無く、空の OU を抱える。OU は後から足し、アカウントを移せる。

### 案B: allow-list の SCP（`FullAWSAccess` を外し、使うサービスを列挙する）を併用する

使うサービスを usecase が増えるたびに SCP へ足すことになり、足し忘れが CI と人の作業を止める。deny-list で拒むものを列挙する方が、拒んでいることを Policy Test で見られる。

### 案C: policy を Root に付けてすべてのアカウントに効かせる

Root へ付けると、誤りが組織のすべてのアカウントを止める。Security と Workloads に掛ける拒否を分けられない。

### 案D: VPC Block Public Access を declarative policy で固定する

インターネットゲートウェイを要るユースケース（公開の ALB など）が在り、除外の設計が先に要る。

### 評価

| 評価軸 | 案A | 案B | 案C | 案D | 採用案 |
| --- | --- | --- | --- | --- | --- |
| Security | 同 | 高 | 中（試さずに全体へ） | 高 | 高 |
| Testability | 同 | 低（拒むものが列挙されない） | 低 | 中 | 中（Policy Test。実環境では試さない） |
| Contract Clarity | 低（空の OU） | 低 | 中 | 中 | 高 |
| Maintainability | 中 | 低（usecase ごとに SCP を変える） | 中 | 低（除外の管理） | 高 |
| Scope Control | 低 | 低 | 中 | 低 | 高 |

評価軸の定義は repository-wide/ADR-0101 (architecture-principles) を参照する。

## 意図的に捨てるもの

- 利用者が SCP・RCP・declarative policy・有効化の policy を足し引きする口
- 使っていないサービスを SCP で丸ごと拒むこと
- Prod の外の主体に、管理アカウントからの role の引き受けを拒むこと

## 保証範囲

- 保証すること: policy の文書の形、reference の plan で、Root と各 OU と管理アカウントへの付け先が宣言と一致すること（`plan.organization_baseline_scp`）
- 保証すること: どの SCP も、`sts:AssumeRoot` の回復の Action を root のセッションに拒まないこと（同）
- 保証しないこと: SCP・RCP が実際に要求を拒むこと。実環境では試さず、文書と付け先の形だけを見る（決定11）
- 保証しないこと: 管理アカウントの主体の操作。SCP と RCP は管理アカウントに効かない
- 保証しないこと: service-linked role の操作。SCP と RCP は service-linked role に効かない
- 保証しないこと: 使うリージョンの外で、CI の plan・apply の role、service-linked role、管理アカウントの主体が動くこと。決定12 の `NotAction` の Action（global のサービスと、`config:*`・`kms:*`・`chatbot:*` など）が使うリージョンの外で打たれること
- 保証しないこと: メンバーの中で CI の role を変えられる主体（メンバーの apply-identity の role、break-glass の role）が、CI の role を書き換えて state へ書くこと
- 保証すること: `inspector-scans` の文書の scan type とリージョンが宣言と一致すること、policy の型が組織で有効な型に在ること、宣言に無い Inspector の型の policy が plan に無いこと（`plan.organization_baseline_scp`）。usecase の root が使うリージョンを `default-regions` の `used_by_partition` から渡すこと（Contract Test）
  - このリポジトリの開発に使う組織では、宣言の形（点検の間か、止める間か）のどちらかちょうどに一致し、scan type とリージョンの混在が無いこと（`PLAN-ORG-13`） <!-- sample:line -->
- 保証すること: `guardduty-enablement` の文書が、宣言の保護プランと agent の管理を、使うリージョンのブロックごとにすべて `@@assign` の `enabled` で持ち、`default` のブロックを持たないこと、宣言に無い GuardDuty の型の policy が plan に無いこと（`plan.organization_baseline_scp`）。usecase の root が使うリージョンを `default-regions` の `used_by_partition` から渡すこと（Contract Test）
  - このリポジトリの開発に使う組織では、切り替えが止める形の間は、`enabled` の代わりに `disabled` で持つこと（Unit Test と Contract Test が切り替え `guardduty_on` と照らす）。`enabled` と `disabled` が混ざる形を拒むこと（`PLAN-ORG-14`） <!-- sample:line -->
- 保証しないこと: 有効化の policy が状態を変えたという因果。付ける前から有効だったアカウントでは、確認が見るのは状態の一致だけである。新しく組織に加わったアカウントと、OU へ移ったアカウントへの効き目は、付けた後の確認が観測しない
- 保証しないこと: メンバーの service-linked role（有効化の policy が当たる前提）
- 保証しないこと: 組織の検知を止める操作と隠す操作の拒否。`deny-detection-stop` は付け先を持たない（決定4）
- 保証しないこと: `deny-detection-stop` を付けた後に、有効化の policy がサービスを有効にできること。policy による有効化を行う主体を、AWS の文書は述べない
- 保証しないこと: 新しい組織を一から立てるとき、信頼アクセスと委任管理者の指定の前に、型の有効化を AWS が受け入れること
- 保証しないこと: 管理アカウントの Inspector。この policy は OU に付き、管理アカウントは OU に入れない
- 保証しないこと: 管理アカウントに role を置いた直後の付けで、GuardDuty が role を見つけること（IAM の反映の遅れ）
- 保証しないこと: メンバーと委任管理者が、policy の持つ scan type を止める操作を拒まれること（AWS の仕様。拒まれなければ止まる要求なので、実環境で試さない）。型を無効にしたときと、policy を外したときの動き

## 検証方法

- Unit Test: `internal/organization/tests/organization.tftest.hcl` が OU の木、policy の一覧と種類、文書、付け先、文書の大きさを固定する
- Policy Test: `conftest/plan/organization_baseline_scp.rego`（`PLAN-ORG-*`）が、mock の plan の組織・Root・OU の値から組んだ path と ID で、文書と付け先を見る。実 plan には掛けない
- Policy Test: `PLAN-ORG-09` が、`deny-baseline-stop` が account-baseline の設定を止める・変える Action のすべてを Resource `*` について拒み、例外が、メンバーの env の CI の apply の role だけであることと、`deny-enable-region` が `account:EnableRegion` を条件なしに拒むことを見る。拒む Action の一覧の正本は account-baseline/ADR-0201 (baseline-settings-changed-only-by-ci-apply) で、Unit Test も同じ一覧を固定する
- Policy Test: `PLAN-ORG-12` が、`deny-detection-stop` が security-tooling/ADR-0201 (detection-stop-denied-by-scp) 決定1 の Action と Resource の組のすべてを拒み、例外が security のアカウントの CI の apply の role の ARN と、dead-letter queue の文の root のセッションだけで、trail の停止と削除の文が条件を持たないことを見る。拒む Action の一覧の正本は security-tooling/ADR-0201 (detection-stop-denied-by-scp) で、Unit Test も同じ一覧を固定する
- Policy Test: `PLAN-ORG-04` が、`NotAction` を、文の形のすべてを専用の規則が閉じる文（使うリージョンの外への要求の拒否。`deny-enable-region` の `NotAction` の文）にだけ許し、その文が `Action` と `NotResource` を持たない Resource `"*"` の Deny であることを見る。拒む範囲は一覧に当たらない Action と読み、回復の Action を root のセッションに拒まないことも同じ規則で見る
- Policy Test: `PLAN-ORG-15` が、使うリージョンの外への要求の拒否の文（`deny-enable-region` の `NotAction` の文）が1つで、`deny-enable-region` の文がそれと opt-in のリージョンの有効化の拒否の2つだけで、key が Sid・Effect・NotAction・Resource・Condition だけで、`NotAction` が宣言（AWS の例の一覧と `chatbot:*`）と件数まで一致し、条件が使うリージョン・例外・`Null aws:AssumedRoot` の3つだけであることを見る。例外は、CI の role の10（宣言のアカウントの ID と policy の名前の project から組む）と、立ち上げの中の env ごとの break-glass の role（宣言のアカウントの ID と、plan の break-glass の role の path と名前から組む）の和集合と、重複なく一致する。立ち上げの中の env は、宣言のメンバーの env のうち、plan に `deny-bootstrap-role` の付与が無い env とする
  - v1.0.0 までは、例外の和集合にメンバーの env の break-glass の role の5つ（名前とアカウントの ID）を足し、15 とする。 <!-- v1.0.0 で削除: #141 -->
- Policy Test: `PLAN-ORG-00`・`PLAN-ORG-01` が、`deny-detection-stop` に限って付け先の空の並びを受け、plan のどの付けもそれに当たらないことを見る
- 実環境: 付け先か文を変えた apply の後、止めてはならない経路が止まらないことを、各 env の CI の plan と apply の成功で見る。拒否そのものは確かめない（決定11）
- 有効化の policy: Unit Test（文書の完全一致と付け先）、Contract Test（リージョンの集合を差し替える run）、`plan.organization_baseline_scp`（`PLAN-ORG-13`・`PLAN-ORG-14`）、`conftest/hcl/resource_order`（付けが委任管理者の指定に明示の依存を持つこと。管理アカウントへの GuardDuty の policy の付けは、GuardDuty の service-linked role にも明示の依存を持つこと）。実環境は、Inspector は `make setup-organization-baseline-inspector-check` で、範囲のアカウントの実効の policy と、Inspector の API で読んだ scan type ごとの状態を、scan type ごとに分けて見る。GuardDuty は `make setup-organization-baseline-guardduty-check` で付け先（管理アカウントへの直の付けを含む）・覆うアカウント・実効の policy（管理アカウントを含む）を、`make setup-organization-baseline-guardduty-member-check` で対象のアカウント（管理アカウントを含む）自身の detector と保護プランを見る。範囲が空のときは成功で終えない。付けた後に確認が通るまで待つ上限は、手順書が持つ
  - このリポジトリの開発に使う組織では、3つの入口は、宣言の形（Inspector は点検の間か止める間か、GuardDuty は止める形）に合わせて、実効の policy と状態を見る <!-- sample:line -->

## 影響

policy を足す、付け先か文を変える変更は、この usecase の変更になる。RCP の付け先を変える変更は、他の変更と同じ昇格に混ぜない（決定4）。

## 見直し条件

- 共有のネットワークや ECR のアカウントを作ると決めたとき（Infrastructure の OU）
- 閉じる運用が始まったとき（Suspended の OU）
- 使うリージョンの集合を変えるとき（repository-wide/ADR-0209）
- dev と stg に掛けたい禁止が分かれたとき
- 公開の経路を持つユースケースが VPC Block Public Access の除外を設計したとき
- AWS が SCP・RCP の評価の対象（管理アカウント、service-linked role、AssumeRoot のセッション）を変えたとき
- 試し専用のアカウントを置くと決めたとき（決定4・11）
- Inspector が Lambda code scanning を、提供の無いリージョンで提供したとき
- Inspector の policy の quota を AWS が公開したとき
