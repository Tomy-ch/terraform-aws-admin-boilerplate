> このファイルは `README.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# terraform-aws-admin-boilerplate

**限定された AWS アーキテクチャとユースケースを、安全かつ再現可能な形で Terraform へエンコードした
参照実装。** 汎用の Terraform module collection ではなく、**自由度より保証可能性を優先する**
（[ADR-0101](docs/adr/0101-architecture-principles.md)）。

何でも書ける口を持たないことが、このリポジトリの性質である。設定は型付きで有限であり
（[ADR-0203](docs/adr/0203-typed-configuration-policy.md)）、任意の値を通す脱出口を持たず
（[ADR-0204](docs/adr/0204-no-generic-escape-hatch.md)）、外部 Terraform module へ依存しない
（[ADR-0205](docs/adr/0205-module-dependency-policy.md)）。いずれも検査で守られており、
規約は暗黙知にせず ADR として明文化している。

## 現在の状態

**Terraform の実装は、bootstrap のユースケースの `state-backend` と `deployment-identity`、ユースケースの `finops` と `network-foundation`、VPC Endpoint の `private-aws-access`、公開の Hosted Zone の `dns-zone`、組織の証跡を保管する `audit-evidence`、通知の `ops-notification`、常駐層のユースケースの `image-registry`、アカウントとリージョンの安全側の設定の `account-baseline`、一般 module の `modules/s3/`・`modules/kms/`・`modules/log-group/`・`modules/vended-log-group/`・`modules/sns/`・`modules/vpc/`・`modules/default-regions/`・`modules/project-token/` だけである。** `state-backend` と `deployment-identity` はどちらも bootstrap の段1-4 の分だけを持ち、`modules/s3/`・`modules/kms/` は `state-backend` が呼び、`modules/kms/`・`modules/log-group/`・`modules/vpc/` は `network-foundation` が呼び、`modules/kms/`・`modules/vended-log-group/` は `audit-evidence` が、`modules/kms/`・`modules/sns/` は `ops-notification` が、`modules/kms/` は `image-registry` が呼ぶ。`modules/default-regions/` は `account-baseline` と `deployment-identity` が呼ぶ。`modules/project-token/` は、`variable "project"` を持つユースケースの root（13）のすべてが呼ぶ。`audit-evidence` は log-archive の workload root が、`finops` と `account-baseline` は管理・security・log-archive・dev・stg・prd の workload root が、`image-registry` は dev・stg・prd の workload root が呼び、`network-foundation`・`private-aws-access`・`dns-zone` を呼ぶ env は無い。そのほかに存在するのは、決定（`docs/adr/`）と、それを守るための機構である。

| 区分 | 状態 |
| --- | --- |
| `docs/adr/` | repository-wide の Accepted ADR。一覧は `docs/adr/README.md` が持ち、`make adr-lint` が構造と相互参照を検査する |
| `.github/workflows/` | CI の定義。必須検査は `.github/settings/rulesets/` と `.github/settings/checks.json` が持つ |
| `.makefiles/` | 検査の定義。`RUNNER_MODE` でホストとコンテナを切り替える |
| `scripts/` | リポジトリ運用機構（Go）。ゲートそのものをテストで固定する |
| `docker/` | 道具を提供するイメージ。版の出所は `mise.toml` だけ |
| `conftest/` | Conftest の Rego と宣言。`plan/` が Policy Test（[`conftest/plan/README.md`](conftest/plan/README.md)） |
| `modules/` | 一般 module の `s3/`・`kms/`・`log-group/`・`vended-log-group/`・`sns/`・`vpc/`・`default-regions/`・`project-token/` だけ |
| `usecases/` | `state-backend/` と `deployment-identity/`（bootstrap の段1-4 の分）と、各アカウントの workload root（`admin/`・`security/`・`log-archive/`・`dev/`・`stg/`・`prd/`）が呼ぶ `ops-notification/`・`finops/`・`account-baseline/` と、log-archive の workload root が呼ぶ `audit-evidence/` と、security の workload root が呼ぶ `security-tooling/` と、dev・stg・prd の workload root が呼ぶ `image-registry/` と、`network-foundation/`・`private-aws-access/`・`dns-zone/`（どの root からも呼ばれない）だけ |
| `env/` | 管理アカウントと、メンバーアカウントの `security`・`log-archive`・`dev`・`stg`・`prd` の、identity root（`<env>/identity/`）と workload root（`<env>/`）だけ |
| `providers/` | provider の版の正本（`providers.toml` と、そこから作る `.terraform.lock.hcl`）。root の lock はその写し（[`providers/README.md`](providers/README.md)） |
| Terraform 側の検査 | fmt / validate / TFLint / `terraform test` / Policy Test（Conftest、入力は plan）と、Conftest によるインフラ内コードの検出・resource の作成の順序の検査・層の規則の検査・root の構成と backend 設定の不変条件の検査（入力は HCL のソースから作る JSON）は `make`・pre-commit・CI に配線済み |

## 使い方

道具は [`mise.toml`](mise.toml) が1箇所で宣言する。3つの実行経路すべてがこのファイルを読む
（[ADR-0503](docs/adr/0503-tool-execution-form.md) 決定1）。

```sh
mise install                 # ホストへ道具を導入する（mise.toml の全エントリ。npm: の道具は除く。エージェント向けの rtk も入る）
make setup-host-tools-install      # うち、手元での実行がホストのものだけ（terraform / AWS CLI / pnpm）。mise.lock の照合値で確かめて入れる
make help                    # 検査とターゲットの一覧
make md-lint                 # 既定は RUNNER_MODE=container（docker compose 経由）
make md-lint RUNNER_MODE=host  # ホストで実行する（npm の道具は起動のたびに lockfile から入れる）
```

`make setup-host-tools-install` が照合値で確かめるのは、新しく入れる取得物だけである。素の `mise install` で同じ版を
先に入れていれば、後で `make setup-host-tools-install` が通っても、照合値で確かめたことにはならない。確かめて入れるには、
その版が入っていない状態から `make setup-host-tools-install` を使う。`mise.lock` に entry の無い platform（Intel の Mac
ほか）では、`make setup-host-tools-install` は道具を入れない。

同じ検査に対して実行環境ごとの定義は作らない。定義は `.makefiles/` が1箇所で持ち、実行環境の差は
起動の前置きだけで表す（同 決定8）。

## 読む順序

1. [`docs/adr/README.md`](docs/adr/README.md) —— **repository-wide の受理された決定の一覧が存在する唯一の場所。**
   番号は前二桁が関心事の群、後二桁が群内のスロットである。
2. [`AGENTS.md`](AGENTS.md) —— このリポジトリでどう作業するか。AI コーディングエージェント向けだが、
   人が読んでも規約として通る。
3. [`scripts/README.md`](scripts/README.md) —— 運用機構が何を検査しているか。
4. [`.github/workflows/README.md`](.github/workflows/README.md) —— CI の起動条件と、GitHub Actions
   固有の制約。

## このリポジトリから派生する

```sh
make setup-repo    # タグ・ブランチ・ラベル・ルールセット・environment・Private Vulnerability Reporting を初期化する
```

**取り消しの効かない操作を含む**（タグの一括削除、デフォルトブランチの移動）。実行前に
[`scripts/repo/repo-setup/`](scripts/repo/repo-setup/) が何をするかを読むこと。

<!-- remover:begin -->
このリポジトリから取り除くものは2つの区分に分かれ、派生リポジトリは区分ごとに取り除くかを決める。

- サンプル: 派生リポジトリが自分の構成に差し替えるもの。どの派生リポジトリも取り除く
- 費用の掛かる道具: public のリポジトリでは無料で使え、private のリポジトリでは費用か外部の契約が要る道具。private で使う派生リポジトリが取り除く

```sh
make setup-remove-samples DRY_RUN=1    # 取り除くものを表示するだけ（setup-remove-licensed も同じ）
make setup-remove-samples              # サンプルを取り除く。commit はしない
make setup-remove-licensed             # 費用の掛かる道具を取り除く。ONLY= で下の domain に絞れる
make setup-remove-all                  # 残っている区分をすべて取り除く
```

一方の区分だけを取り除いた木には、もう一方を後で取り除く道具が残る。両方を取り除くと、道具そのものも消える。
何がどの区分で、どう印を置くかは [`scripts/README.md`](scripts/README.md) の `sample-remove/` の行が持つ。

| domain | 取り除くもの | private のリポジトリで要るもの |
| --- | --- | --- |
| `github-code-security` | CodeQL（`codeql.yaml`）、Dependency Review（`dependency-review.yaml`）、各走査の SARIF の code scanning への送信。Scorecard と Image Scan は残り、結果は artifact と job の要約に残る | GitHub Code Security。Team か Enterprise の plan で買え、active committer ごとに月 $30。CodeQL の CLI のライセンスは、有料の GitHub Advanced Security の下でなければ、OSS でないコードの解析と CI での database の生成を許さない |
| `sonarcloud` | SonarCloud の走査（`sonarcloud.yaml`、`sonar-project.properties`、`scripts/repo/sonar-findings`） | SonarCloud の組織とプロジェクト、`SONAR_TOKEN`。private のプロジェクトは 50k 行まで無料で、超えると有料の plan（月 $34 から） |

料金は GitHub の Security plans の頁、GitHub Docs の「About code scanning」「About dependency review」、
`github/codeql-cli-binaries` の `LICENSE.md`、SonarQube Cloud の料金の頁で、2026-12-24 に確かめた。料金と条件は
変わりうる。数字は頁を要約して読んだもので、頁の原文と一字ずつは照合していない。

`SONAR_TOKEN` の secret と SonarCloud の側のプロジェクトは、取り除いても残る。人が消す。
<!-- remover:end -->

<!-- sonarcloud:begin -->
SonarCloud を残す場合は、SonarCloud にプロジェクトを作り、`SONAR_TOKEN` を Actions の secret に
登録する。登録するまでは、走査は Pull Request に「NOT RUN」と書くだけで落ちない。Pull Request の
解析が新しく報告した所見に影響の重大度 BLOCKER か HIGH があれば、`sonarcloud.yaml` の findings の job が
落ちる。抑止は `sonar-project.properties` に理由を添えて置く。SonarCloud の画面で Accept・False positive に
しても抑止にならず、数える。
<!-- sonarcloud:end -->

### private のリポジトリで使うときの前提

道具を取り除いても、次の3つは private のリポジトリで GitHub の plan の条件に当たる。

- **Actions の実行時間。** public のリポジトリでは標準の runner の実行は無料である。private のリポジトリでは、plan の
  無料の枠を超えた分が課金される（GitHub Docs の「GitHub Actions billing」の頁）。このリポジトリは Pull Request と
  線への push のたびに多くの検査を走らせるので、枠を超えやすい。無料の枠の表し方は頁によって違う。GitHub の料金の頁は
  Free で月 2,000 分、Team で月 3,000 分と書き、GitHub Docs は Free で月 $12、Team で月 $18 の分と書く。
- **environment の承認者と待ち時間。** GitHub Free・Pro・Team の plan では、承認者（required reviewers）と待ち時間は
  public のリポジトリでだけ使える。GitHub Free では、private のリポジトリに environment そのものを置けない（GitHub Docs の
  「Deployments and environments」「Managing environments for deployment」の頁）。このリポジトリは
  `.github/settings/environments.json` の `reviewers` で environment に承認者を置くので、private では
  GitHub Enterprise が要る。無ければ承認の段が効かない。
- **ruleset と保護ブランチ。** GitHub Free の組織では public のリポジトリでだけ使え、private では GitHub Team 以上が
  要る（GitHub の料金の頁、GitHub Docs の「About protected branches」の頁）。このリポジトリの保護設定（`.github/settings/`）は
  ruleset で置く。

上の条件は 2026-12-24 に各頁で確かめたもので、変わりうる。頁を要約して読んだもので、頁の原文と一字ずつは照合していない。

## ライセンス

[MIT](LICENSE)
