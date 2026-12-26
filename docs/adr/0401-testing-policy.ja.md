> このファイルは `0401-testing-policy.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# ADR-0401: テストを第一級の設計要件とする

- Status: Accepted
- Date: 2026-10-21
- Scope: repository-wide
- Related: ADR-0101, ADR-0102, ADR-0201, ADR-0202, ADR-0203, ADR-0207, ADR-0301

## Context

Infrastructure as Codeでは、構文的に正しいことと、期待するインフラが構築されることは一致しない。`terraform plan` の成功は、Terraformとして妥当な構成であることしか示さない。

さらに、AWS上でresourceが正常に作成できることと、次が成立することも別問題である。

- セキュリティ要件を満たす
- boilerplateとしての契約を満たす
- 意図したネットワーク境界を維持する
- 最小権限になっている
- 変更により既存ユースケースが破壊されない

これらは異なる故障モードであり、単一のテスト手段では検出できない。

一方、実AWS環境を用いるテストは、実行時間・費用・環境の後始末の面でコストが高い。実環境で作って壊すための器（専用のアカウント、作成と破棄の権限、破棄の後の残留の照合）は、それ自体が維持と検証の対象になる。変更の経路は、plan・デプロイブランチへの apply・drift の検出で、既に実環境へ当たっている。

したがって、故障モードごとに検出手段を割り当て、実環境を要する故障モードは、変更の経路が既に実環境へ当たる場所で見る必要がある。

## Decision

### 原則

1. Terraformコードは「`terraform plan` が成功する」ことのみをもって正しいと判断しない。
2. 異なる故障モードは、異なる種類のテストで検出する。
3. テスト方法を説明できない設定・機能を公開しない。検証できない主張を保証として扱わない（ADR-0101 決定9、ADR-0301 決定20）。

### レイヤーと責務

4. テストレイヤーとその責務を以下とする。

   | レイヤー | 検出する故障モード | 実AWS |
   | --- | --- | --- |
   | Static Analysis | 構文・書式の逸脱、既知の誤設定パターン、本リポジトリの規約違反（`any` の使用、`extra_*` variable、外部module source等） | 不要 |
   | Contract Test | 公開variable / outputのschemaの意図しない変更（ADR-0202 決定4） | 不要 |
   | Policy Test | security / reliability invariantの違反（ADR-0301 決定20） | 不要 |
   | Unit Test | 入力から構成を導出するロジックの誤り（条件分岐、意味論的入力からの導出） | 不要 |
   | Integration Test | resource間の結合、AWS API側の制約（作成順序、属性の相互排他、置換条件） | 必要 |
   | E2E Test | 利用者視点の振る舞い（到達性、実行結果、権限境界の実効性） | 必要 |

5. AWS実環境を必要とするのは Integration Test と E2E Test に限る。**このリポジトリでは実環境で走らせない。担う故障の種類は plan・昇格の apply・drift で見る。** それぞれが見るものを次に限る。

   | レイヤー | plan で見る | 昇格の apply で見る | drift で見る |
   | --- | --- | --- | --- |
   | Integration Test | 置換条件（plan が置換と示す変更）、参照の解決、AWS の読み取りで決まる値 | 作成順序と属性の相互排他の制約。prd の受付は、同じ木の develop か staging への apply の成功を先に求める（ADR-0603 決定43） | apply の後に AWS 側で変わった属性、Terraform の外での変更と削除（ADR-0601 決定12） |
   | E2E Test | 見ない（宣言の上の権限境界は Policy Test が見る） | 見ない（apply の成功は、AWS API が宣言を受け付けたことだけを示す） | 到達性と権限境界を決める resource の実態が、宣言から外れたこと |

   plan・昇格の apply・drift で見ない故障の種類は、保証しない（決定12）。

6. Static Analysis / Contract Test / Policy Test / Unit Test は、AWS credentialsなしで実行可能であることを要件とする。Providerのmock機能を用いて実現する。

### テスト対象としない領域

7. 以下をテスト対象としない。

   - AWS Provider自体の挙動（Providerがschemaどおりに動作すること）
   - AWSサービス自体の可用性・性能
   - 利用者のアプリケーションコード
   - サポート対象外と宣言した構成（ADR-0102）

### 実行範囲

8. 実行契機ごとの実行範囲を以下とする。

   | 契機 | 実行するレイヤー |
   | --- | --- |
   | Pull Request | Static Analysis / Contract Test / Policy Test / Unit Test |
   | 選んだ ref への手動の起動 | Pull Request と同じ4層 |

   Integration Test と E2E Test を走らせる契機を持たない（決定5）。plan は Pull Request と昇格の Pull Request で、apply はデプロイブランチへの merge の後で、drift の検出は定期実行で行う（ADR-0601）。

### fixtureとreference

9. 各サポート対象ユースケースは、最低1つのreference（推奨構成を表す root。置き場は ADR-0102 決定12）を持つ。
10. referenceはdocumentationであると同時にtest fixtureとして扱う。テストから参照されないreferenceを置かない。
11. referenceは、そのユースケースの推奨構成を表現する。サポート対象外の構成をreferenceとして示さない。

### 実環境で走らせない層の扱い

12. 決定5 の表で plan・昇格の apply・drift のどれも見ない故障の種類を、それを持つユースケースの ADR の保証範囲に「保証しないこと」として記す。少なくとも次を含む —— 意図して壊した状態からの回復が働くこと、AWS API の実際の要求の副作用（拒否されるべき要求が実際に拒まれること、Terraform の外で作られる resource が回収されること）、destroy の後に残る resource。層や道具を削る場合も、削ることで検出できなくなる故障モードを明示する（ADR-0207 決定14と同じ判断様式）。

### Policy as Code

13. security invariantの検証はPolicy Testとして実装し、レビューによる目視確認に依存しない。
14. Policy Testは、Terraformのplan出力（機械可読形式）を対象とする。実装形式の選定は本ADRで固定しない。
15. ADR-0301 決定20に該当するinvariantは、Policy Testとして実装されて初めて「保証されている」と扱う。

## 検討した代替案

### 案A: `terraform validate` と `plan` の成功のみを検証する

実行コストは最小だが、security invariant、公開契約、実際の振る舞いのいずれも検証できない。ADR-0101・ADR-0301が主張する保証を裏付けられない。

### 案B: 実環境テスト（Integration / E2E）中心に統一する

実挙動を直接検証できるが、Pull Requestごとの実行が現実的でなく、フィードバックが遅い。契約の破壊やsecurity invariantの違反を、実環境の失敗としてしか検出できない。

### 案C: 全レイヤーを全契機で実行する

網羅性は最大だが、費用と実行時間により実行頻度が下がり、結果的にテストが迂回される。

### 案D: Integration / E2E を、実環境に作って壊す複製で走らせる

実挙動を Pull Request の後、本番相当より前に直接検証できる。ただし、複製を作って壊す専用のアカウント、作成と破棄と掃除の権限、破棄の後の残留の照合が、それぞれ維持と検証の対象になる。複製を作れない常駐の構成（認証の経路、組織の構造、アカウントに1つしか置けない設定）は、結局 Policy Test と拒否の確認と drift で代えることになる。器の維持の費用が、plan と昇格の apply で prd の前に現れない故障モードの検出に見合わない。

### 評価

| 評価軸 | 案A: plan成功のみ | 案B: 実環境中心 | 案C: 全契機で全実行 | 案D: 実環境の複製 | 採用案: 層別 + 変更の経路で見る |
| --- | --- | --- | --- | --- | --- |
| Security | 低 | 中（検出が遅い） | 高 | 高 | 中（実際の要求の拒否は見ない） |
| Testability | 低 | 中 | 高 | 高 | 中 |
| Contract Clarity | 低 | 中 | 高 | 高 | 高 |
| Reproducibility | 低 | 中 | 高 | 中（残留の照合を要する） | 高 |
| 実行コスト | 低 | 高 | 高 | 高 | 低 |
| フィードバック速度 | 高 | 低 | 低 | 中 | 高 |

## 意図的に捨てるもの

- Pull Requestの時点で実環境の挙動まで検証すること
- 本番相当へ入る前に、実環境で作って壊す複製で Integration / E2E を走らせること
- AWS Provider自体およびAWSサービス自体の検証
- サポート対象外構成に対する検証

## 保証範囲

- 保証すること: サポート対象ユースケースについて、公開契約・security invariant・導出ロジックが、それぞれ対応するレイヤーで検証されていること。Integration / E2E の故障の種類のうち、決定5 の表が plan・昇格の apply・drift に割り当てたものが、その場所で見られること
- 保証しないこと: 利用者視点の振る舞い（到達性、実行結果、権限境界の実効性）。拒否されるべき要求が実際に拒まれること。意図して壊した状態からの回復が働くこと。Terraform の外で作られる resource が回収されること。destroy の後に resource が残らないこと。prd の前に apply される develop・staging と prd の間で、入力・権限・AWS の状態が違うことによる失敗（ADR-0603 決定43 の保証範囲）。runner の image の更新など、木の外の変化で壊れた検査に、次の Pull Request・線への push・手動の起動より前に気づくこと（決定8）

## 検証方法

本ADR自体の遵守は、以下で検査する。

- 各サポート対象ユースケースにreferenceが存在し、テストから参照されていること
- 各サポート対象ユースケースにContract TestおよびPolicy Testが存在すること
- Pull Request契機のテストが、AWS credentialsなしで完了すること
- 決定8 の手動の起動の行の Pull Request の4層は、`.github/workflows/scheduled-verify.yaml` が手動の起動で、Pull Request と線の検証（`line-verify.yaml`）と同じ tree の検査として走らせる。`make required-check-lint` が、その workflow が手動の起動だけで走ること、呼ぶ検査の集合が線の検証の tree の検査と一致し条件なしに呼ぶことを確かめる。`.github/settings/checks.json` の宣言は、呼ぶ検査の集合を持つ。その検査が4層のどれを走らせるかは呼び先の workflow と make の入口が持ち、検査は確かめない（`.github/settings/checks.json` の変更は code owner の review が見る。呼び先の workflow の変更は、CODEOWNERS が所有者を指定したものに限ってそれが見る）。

## 影響

- 新しい公開設定の追加は、検証手段の追加を伴う。
- 実環境で Integration / E2E を走らせないため、Provider更新時のレビュー範囲が重要になる（ADR-0206 決定12）。
- referenceの追加・変更はテスト資産の変更として扱われる。
- Integration Test が担う故障の種類のうち昇格の apply で見るもの（決定5）は、本番相当より前には、develop か staging への昇格の apply で初めて現れる。その apply の失敗の回復は、リリース線への revert とその昇格になる（ADR-0601）。
- ユースケースの ADR は、決定12 の「保証しないこと」を持つ。

## 見直し条件

- 実環境を必要とせずにIntegration相当の検証が可能な手段が実用化された場合
- 昇格の apply で初めて現れる故障（決定5 の表で plan が見ないもの）が、prd への昇格の前に反復して見つかった場合
- 決定12 の「保証しないこと」に置いた故障の種類が、本番相当で見つかった場合
