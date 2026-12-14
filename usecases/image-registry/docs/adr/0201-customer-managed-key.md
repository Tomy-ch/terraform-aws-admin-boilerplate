# ADR-0201: repository をアカウントに1本の CMK で暗号化する

- Status: Accepted
- Date: 2026-11-19
- Scope: image-registry
- Related: repository-wide/ADR-0207, repository-wide/ADR-0301, repository-wide/ADR-0501

## Context

ECR の暗号化の既定は AES256 で、FSBP と CIS AWS Foundations Benchmark はそれを不合格にしない。ECR.5（CMK による暗号化）は FSBP に含まれない。一方、このリポジトリの Security の道具のうち Checkov（CKV_AWS_136）と KICS（0e32d561）は CMK を要求し、AES256 では抑止が2つ要る。暗号化の設定は repository の作成の後に変えられない。

## Decision

1. repository を `encryption_type = "KMS"` で、このユースケースが持つ CMK（`modules/kms`）で暗号化する。暗号化方式を入力にしない。
2. 鍵はアカウントに1本とし、この呼び出しが作るすべての repository（決定5 のほかの project の token の repository を含む）が共有する。
3. 鍵の Key Policy は、ECR 経由（`kms:ViaService = ecr.<region>.amazonaws.com`）の `kms:CreateGrant`・`kms:DescribeKey` を、入力 `registry_manager_role_arn` の role だけに許す（`modules/kms` の `via = "ecr"`）。ECR は repository の作成者の権限で grant を作る（Amazon ECR User Guide「Encryption at rest」）。repository の削除で ECR が送る grant の廃止（`kms:RetireGrant`）は、Key Policy では効かないので Key Policy に置かず、repository を消す主体の IAM の側に ECR 経由で要る（AWS KMS Developer Guide「Retiring and revoking grants」）。
4. 鍵（`modules/kms` の呼び出し）だけを、provider の別名 `aws.shared_key` で作る。呼び手は、通常の provider と同じアカウント・リージョン・role の provider を渡し、共通の tag を両方に同じ値で付ける。権限の条件として払い出された所有の tag の対は、`aws.shared_key` の既定の tag にだけ足す（repository-wide/ADR-0204 決定5 の所有の tag）。この別名で作る資源は、鍵・Key Policy・alias に限る。repository と push の role は通常の provider で作る。
5. 1つの呼び出しが、`project` の token の repository に加えて、入力 `project_repositories` に渡した、ほかの project の token の repository を持てる。repository の名前は `<token>-<env>/<論理名>`、push の role の名前は `<token>-<env>-ecr-publish-<論理名>` とし、鍵と alias の名前は `project` から導く（決定2 の1本）。token は `project` と同じ規則とし、`project` と異ならせる。鍵を外から受ける入力は置かない。移管の後に新しい token の repository を足すときは、移管した鍵を持つ呼び出しに足す（鍵と alias の書き手を1つに保つ）。

## 検討した代替案

### 案A: AES256 を明示する

公式推奨からの逸脱ではないが、Checkov と KICS の抑止が要る。抑止できない値で満たせる所見を抑止しない（repository-wide/ADR-0501 決定13）。ECR.5 も満たさない。

### 案B: AWS 管理鍵（`aws/ecr`）

Checkov は通るが、KICS は CMK の ID を要求する。鍵を使う主体を Key Policy で名指せない。

### 案C: repository ごとに鍵

費用が repository の数に比例し、保証は増えない。

### 案D: 既存の鍵を外から受ける入力

鍵の ARN、または鍵を持つ側の token から alias を引く形。鍵の書き手が1つであることと、Key Policy が grant を許す role が呼び出しの間で食い違いうる。鍵を持つ呼び出しを誤って受ける側に切り替えると、state の鍵・alias・Key Policy が削除の対象になる。

### 案E: 鍵に tag を渡す変数

image-registry と `modules/kms` に tags の変数を足す形。repository-wide/ADR-0204 決定5 の、種別単位の tag の入力に当たる。

## 保証範囲

- 保証すること: repository がこの usecase の CMK で暗号化され、Key Policy が ECR 経由の `kms:CreateGrant` の許可先を、入力 `registry_manager_role_arn` が示す role に限ること
- 保証すること: `project_repositories` の repository も、`project` の repository と同じ1本の鍵で暗号化されること。`aws.shared_key` で作る資源が鍵・Key Policy・alias に限られること
- 保証しないこと: 呼び出し元が `registry_manager_role_arn` に指定した role（本リポジトリの workload root では apply の role、サービス基盤のリポジトリへの移管の後は資源の role）の要求で、ECR が Key Policy のこの形で grant を作れること。Integration（sandbox の複製）が見るのは、検証の role での grant の作成と廃止である
- 保証しないこと: 呼び手が `aws.shared_key` に通常の provider と同じアカウント・リージョン・role を渡すこと、その provider でほかの用途の鍵を作らないこと

## 検証方法

- Unit Test: `modules/kms/tests/policy.tftest.hcl` の `roles_via_ecr` が Key Policy の文を見る
- Unit Test: `tests/naming.tftest.hcl` が、2つの token の repository が同じ鍵の ARN で暗号化され、鍵と alias が1つで、alias が `project` から導かれることを見る
- Contract Test: `tests/contract.tftest.hcl` が、provider の別名を渡す呼び出しと、`project_repositories` を省いたときの既存の出力の形を固定する
- Policy Test（`plan.image_registry` の PLAN-ECR-13）: grant を許す role の名前の接頭辞を、同じ instance の鍵の alias から取る
- Policy Test（`plan.kms_key_policy`）: Key Policy の委任と Principal の形（`PLAN-KMS-*`）
- Security: Checkov CKV_AWS_136、KICS 0e32d561、Trivy AVD-AWS-0033
- Integration（sandbox の複製）: `grants` が repository の作成の後に repository ごとの grant が在ることを、`grants-retired` が repository の削除の後に grant が残っていないことを見る。作り手は検証の role で、IAM の側に `kms:CreateGrant` を持たず、ECR 経由の `kms:RetireGrant` を持つ

## 影響

鍵の費用と、push・pull ごとの KMS の要求が掛かる。repository を消す主体の IAM に ECR 経由の `kms:RetireGrant` が無いと、ECR の grant の廃止が拒まれて grant が残り、鍵の grant の上限に数えられる（Amazon ECR User Guide「Encryption at rest」）。本リポジトリの workload root の apply の role は repository を消さないので、これを持たない（deployment-identity/ADR-0201 決定13）。サービス基盤のリポジトリの資源の role にも常駐 repository の削除を与えない（deployment-identity/ADR-0003 決定4）。

## 見直し条件

- ECR が暗号化の設定の変更を許したとき
- Security の道具が AES256 を所見としなくなったとき
