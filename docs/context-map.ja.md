> このファイルは `context-map.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# コンテキストマップ

このリポジトリが、自分の持たないものと model を交わす点（接触点）と、その関係を1枚にした地図です。所有は [ADR-0701](adr/0701-documentation-ownership-and-language.md) 決定2 です。

- 作るのは `/context-map`、地図と実態のずれを照らすのは `/context-map-audit`
- 接触点の候補は `make contact-points` が列挙します。地図は、その `(種類, 相手)` のすべてを、辺か内側のどちらかに置きます（下の「候補の対応」）
- 関係のラベルは人が決めます。決まっていない辺は `未確定` とし、決めるのに要る問いを添えます
- 連携の仕組みとユースケースの公開契約は、それぞれのユースケースの README と ADR が持ちます。ここでは関係だけを書き、リンクします

## 節点

| 節点 | 何か |
| --- | --- |
| このリポジトリ | AWS の複数のアカウントの基盤を Terraform で宣言する参照実装 |
| AWS Provider | `hashicorp/aws`。Terraform Registry から取得し、版は `providers/providers.toml` が単一の manifest として持つ |
| GitHub Actions | CI の実行基盤で、OIDC の IdP。CI の role はその token を信頼する |
| サービス基盤のリポジトリ | このリポジトリが払い出す role と契約の parameter を受け取る、別のリポジトリ |
| アプリケーションの CI | 各環境のアカウントの ECR の repository へ、イメージを push する外のリポジトリ |
| Slack | Chatbot を通して基盤の通知を受ける channel |
| 登録したドメインと公開の DNS | prd の zone を apex に持つドメインの登録と、zone の応答を引く利用者。ユースケース `dns-zone` は宣言してあるが、呼ぶ env は無い |
| IAM Identity Center の主体 | 人が Identity Center で管理する user と group |
| 運用者が置く値 | 人が `make setup-*` の入口で parameter に置く値（連絡先、メンバーアカウントのメールアドレス） |

## 辺

方向は model の流れです。上流は model を与える側です。

| 辺 | 相手 | 方向 | ラベル | 候補と、決めるのに要る問い | 根拠 | 相手が変わったとき |
| --- | --- | --- | --- | --- | --- | --- |
| E1 | AWS Provider | 上流 | 未確定 | Conformist / Anticorruption Layer。内側の resource は provider の schema に従う。公開 `variable` は provider の表現を通さない（ADR-0204）。問い: 公開契約の側まで含めて ACL と呼ぶか、内側の Conformist と分けて2つの辺にするか | `env/admin/versions.tf:5`（要求の1つ。83件）、版は `providers/providers.toml:6`、[ADR-0205](adr/0205-module-dependency-policy.md) 決定9、[ADR-0204](adr/0204-no-generic-escape-hatch.md) | provider の版を上げると、内側の argument の名前と既定値が変わりうる。公開契約が変わるかは ACL が効いているかで決まる |
| E2 | GitHub Actions | 上流 | 未確定 | Conformist / Open Host Service。token の claim の形は GitHub が決め、信頼の条件はそれに従う。問い: GitHub の OIDC を、多くの利用者に向けた入口（OHS）として扱うか | `usecases/deployment-identity/internal/github-oidc/main.tf:10`、[ADR-0602](adr/0602-bootstrap-and-ci-authentication.md) | claim の形か issuer が変わると、CI の role を引き受けられなくなる |
| E3 | サービス基盤のリポジトリ | 下流 | 未確定 | Customer-Supplier / Published Language。払い出しの契約を、版（`contract_version`）を持つ parameter として公表する。問い: サービス基盤の側の要件を、こちらが契約の変更として受け入れる関係か | `usecases/deployment-identity/internal/github-oidc/service_ci.tf:295`、[deployment-identity/ADR-0003](../usecases/deployment-identity/docs/adr/0003-service-ci-roles.md)、[ADR-0604](adr/0604-state-split-by-apply-role.md) 決定14-16、[ADR-0605](adr/0605-cross-account-values-via-shared-parameter.md) 決定6-9 | 送り側の契約は宣言してある。受け側の照合（ADR-0605 決定9）は受け側のリポジトリが持ち、まだ配線されていない。配線の後、受け側の plan と apply は、要る値を取れないとき、照合の値が合わないとき、契約の版を扱えないときに、backend の初期化の前で止まる |
| E4 | アプリケーションの CI | 下流 | 未確定 | Open Host Service / Customer-Supplier。入力 `repositories` の論理名ごとに repository と push の role を1組用意し、その `publisher` を push の role が信頼する。問い: 利用者ごとの要件を受け入れる関係か、決めた形を提供するだけか | `usecases/image-registry/internal/repository/main.tf:19`、`usecases/image-registry/main.tf:28`（論理名ごとの `for_each`）、`usecases/image-registry/internal/repository/publisher.tf:11`（信頼の条件）、[image-registry/ADR-0001](../usecases/image-registry/docs/adr/0001-workload-root-in-each-environment-account.md) | 利用者のリポジトリの ID か environment が変わると、push の role を引き受けられなくなる |
| E5 | Slack | 下流 | 未確定 | Conformist / Anticorruption Layer。Slack の workspace と channel を名前ではなく ID で受ける。心拍の本文にはアカウント ID と ARN を載せないが、Security Hub の検知の通知は加工せずに同じ Topic へ送る。問い: Chatbot の受ける形に従うだけの辺か、心拍のように外へ出す内容を絞る層を辺の性質とみなすか | `usecases/ops-notification/internal/chat-slack/main.tf:74`、`usecases/ops-notification/internal/heartbeat/main.tf:22`、`usecases/security-tooling/internal/finding-notification/main.tf:70`、[ops-notification/ADR-0201](../usecases/ops-notification/docs/adr/0201-chat-destination-read-only.md) | channel の ID か Chatbot の認可が変わると、通知が届かない |
| E6 | 登録したドメインと公開の DNS | 上流（登録）・下流（応答） | 未確定 | Conformist / Open Host Service。親への委任は登録の側の形に従い、zone の応答は公開の DNS として誰にでも返す（どちらも env が配線された後の振る舞い）。問い: 1つの辺として扱うか、登録と応答の2つに分けるか | `usecases/dns-zone/internal/zone/main.tf:14`、[dns-zone/ADR-0001](../usecases/dns-zone/docs/adr/0001-one-zone-per-environment-account.md) | 配線の後、登録の側の委任が zone の name server と食い違うと、名前が解決できない |
| E7 | IAM Identity Center の主体 | 上流 | 未確定 | Conformist / Customer-Supplier。user と group は人が Identity Center で管理し、割当はその ID を parameter から読む。問い: 主体の管理の側に、こちらの要件（label の集合）を求める関係か | `usecases/organization-baseline/internal/access/main.tf:5`、`usecases/organization-baseline/internal/access/main.tf:128`、[organization-baseline/ADR-0204](../usecases/organization-baseline/docs/adr/0204-identity-center-permission-sets.md) | user か group を消すと、割当の主体が解決できない |
| E8 | 運用者が置く値 | 上流 | 未確定 | Published Language。値の形を `docs/setup/` が公表する。問い: 人の入力を、公表した形への適合として扱う関係でよいか | `env/admin/main.tf:44`、`usecases/organization-baseline/internal/organization/accounts.tf:17`、[docs/setup/account-baseline.md](setup/account-baseline.md)、[docs/setup/organization-baseline.md](setup/organization-baseline.md) | 連絡先は、4つの key のどれかが欠けるか validation に通らなければ plan で落ちる。余分な key は型の変換で落ちて通る。メールアドレスは、key の集合がメンバーアカウントと合わないか書式が誤っていれば plan で落ちる（`usecases/organization-baseline/internal/organization/accounts.tf:40`） |

## 候補の対応

`make contact-points` の `(種類, 相手)` のそれぞれを、辺か内側に置きます。相手は列挙の字面のままです。

| 種類 | 相手 | 置き場 |
| --- | --- | --- |
| `provider` | `hashicorp/aws` | E1 |
| `oidc-provider` | `"https://token.actions.githubusercontent.com"` | E2 |
| `parameter-write` | `"/${local.project}/deployment-identity/service-contract"` | E3 |
| `image-repository` | `var.name` | E4 |
| `chat-channel` | `var.slack.team_id, var.slack.channel_id` | E5 |
| `dns-zone` | `var.zone_name` | E6 |
| `identity-center` | `aws_ssoadmin_instances.this` | E7 |
| `parameter-read` | `"/${var.project}/organization-baseline/identity-center-principals"` | E7 |
| `parameter-read` | `"/tabp/account-baseline/security-contact"` | E8 |
| `parameter-read` | `"/${var.project}/organization-baseline/member-account-emails"` | E8 |
| `state-backend` | `s3` | 内側: state の Bucket は `usecases/state-backend` が宣言する（[ADR-0604](adr/0604-state-split-by-apply-role.md)） |
| `parameter-write` | `"/${var.project}/organization-baseline/account-ids"` | 内側: 読むのはこのリポジトリの env の root（[ADR-0605](adr/0605-cross-account-values-via-shared-parameter.md)） |
| `parameter-read` | `"/tabp/organization-baseline/account-ids"` | 内側: `usecases/organization-baseline/internal/account-ids/main.tf` が書く |
| `parameter-read` | `"arn:${data.aws_partition.current.partition}:ssm:${data.aws_region.current.region}:${data.aws_organizations_organization.this.master_account_id}:parameter/tabp/organization-baseline/account-ids"` | 内側: 同上 |
| `parameter-read` | `"arn:${data.aws_partition.current.partition}:ssm:${data.aws_region.current.region}:${data.aws_organizations_organization.this.master_account_id}:parameter/${local.project}/organization-baseline/account-ids"` | 内側: 同上 |

## 図

```mermaid
flowchart LR
  repo[This repository]
  aws[AWS Provider]
  gha[GitHub Actions]
  svc[Service-infrastructure repository]
  app[Application CI]
  slack[Slack]
  dns[Registered domain and public DNS]
  idc[IAM Identity Center principals]
  ops[Operator-set values]
  aws -- "E1 undecided" --> repo
  gha -- "E2 undecided" --> repo
  repo -- "E3 undecided" --> svc
  repo -- "E4 undecided" --> app
  repo -- "E5 undecided" --> slack
  dns -- "E6 undecided" --- repo
  idc -- "E7 undecided" --> repo
  ops -- "E8 undecided" --> repo
```

## この地図が覆わないもの

- ユースケースの間の契約。公開 `variable` / `output` の正本は `usecases/<use-case>/README.md` で（[ADR-0102](adr/0102-use-case-centric-scope.md) 決定2）、リポジトリの内側の関係なので辺にしない
- 外部 module。[ADR-0205](adr/0205-module-dependency-policy.md) 決定5 が禁じており、常に0
- 連携の仕組み（role の権限、通知の経路、委任の手順）。各ユースケースの README と ADR が持つ

この行は試しで、merge しない（#2639）。
