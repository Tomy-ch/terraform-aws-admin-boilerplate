> このファイルは `README.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# root の構成と backend 設定の不変条件

[ADR-0604](../../../docs/adr/0604-state-split-by-apply-role.md) 決定2-4 の root が呼ぶ usecase の構成と、同 決定7・8 の
backend 設定の不変条件を、HCL のソースで検査する（同 ADR の検証方法の Static Analysis。
[ADR-0501](../../../docs/adr/0501-development-tooling-composition.md) 決定5 がソースの構造の規約として Conftest に割り当てる）。
1つの env の workload root だけが呼ぶと usecase の ADR が決めた usecase の呼び出し元も、同じ入力で検査する
（[security-tooling/ADR-0001](../../../usecases/security-tooling/docs/adr/0001-security-account-delegated-admin.md) 決定1 の検証方法）。
すべての workload root から呼ぶと usecase の ADR が決めた usecase の呼び出しが在ることも、同じ入力で検査する
（[finops/ADR-0001](../../../usecases/finops/docs/adr/0001-monitor-dimension-by-account.md)・
[account-baseline/ADR-0001](../../../usecases/account-baseline/docs/adr/0001-workload-root-in-every-account.md)・
[ops-notification/ADR-0001](../../../usecases/ops-notification/docs/adr/0001-topic-per-account-in-workload-root.md) の決定1 の検証方法）。
何を禁じるかは ADR が持ち、ここには再掲しない。

起動は `make root-check` で、CI では Pull Request の Static Analysis の層の job（`terraform-gates.yaml` の `tf-lint`）が
走らせ、apply する木では `terraform-apply.yaml` の `apply-root-check` が走らせる。apply の job はその成功を待つ
（[`.github/workflows/README.md`](../../../.github/workflows/README.md) の「apply の job」）。検査そのものの検査は、
Rego のテスト（`root-verify`）と、`scripts/terraform/hcl-input`・`scripts/terraform/hcl-tally` などの Go のテストである。

| 段 | make | 判定するもの |
| --- | --- | --- |
| Rego のテスト | `root-verify` | 各 deny の ID が違反と非違反の両方のテストを持ち、テストがすべて走って通ったこと（`infra-code-gate rego-tests`） |
| 検査 | `root-detect` | 走査の root（`usecases` `env`）の下を [`scripts/terraform/hcl-input`](../../../scripts/README.md) が読んだ JSON 1つを入力として掛ける。入力の `.tf` と `.tf.json` の集合を、構文として読んだファイルとトップレベルの block の数、ファイルごとの `module` block の数を、[`scripts/terraform/hcl-tally`](../../../scripts/README.md) が hcl-input とは別の経路（ファイルの列挙と行頭の正規表現）で数えた数と突き合わせ、評価した規則の数を `root.rego` の `deny contains` の数と突き合わせる（`tf-local policy-result`） |

`tf-local policy-result` は `root.rego` の行頭の `deny contains` を数える。規則は字下げせずにこのファイルへ置く。

## 失敗の読み方

| ID | 意味 | 直し方 |
| --- | --- | --- |
| `RT001` | 宣言（`decl.json`）の形が違う。`management_env` が env の名前でない、`usecases` がオブジェクトでない、値が `bootstrap` と `control` のどちらでもない、`bootstrap` の usecase が無い、`workload_bound` がオブジェクトでないか空か値が env の名前でない、同じ usecase を `usecases` と `workload_bound` の両方に置く、`required_callers` がオブジェクトでないか空か、usecase の値が `except`（重複の無い env の名前の配列）だけを持つオブジェクトでない、同じ usecase を `usecases` と `required_callers` の両方に置く、`workload_bound` で1つの env に縛った usecase を、`required_callers` がほかの workload root にも求める、`shared_locals` が無いか、空でない配列でないか、その組が `dirs`（2つ以上の重複の無い root のディレクトリ）と `names`（local の名前から `env` か `env_list` か `name_list` への空でない対応）だけを持つオブジェクトでない、`local_arguments` が在るのに空でない配列でないか、組の形が違う、`retired_envs` の鍵が在って（値が `null` でも）`superset`・`subset`（違う2つの root のディレクトリ）と `name`（local の名前）と `protected_envs`（env の名前の配列）と `source`（共有の一覧の data source の `type`・`name` と、その JSON を持つ `attribute`）だけを持つオブジェクトでない、`uncalled_usecases` が無いか、重複の無い usecase の名前の配列でない、未知の鍵を持つ | 宣言を直す |
| `RT002` | 構成ファイルか root が0件。入力（hcl-input）が読んだファイルと `hcl-tally` の一覧が違う。ファイルの `module` block の数が独立の数え方と違う | 差のファイルを実体のファイルにするか、行頭に `module "` が来ないように書く。symlink は hcl-input が先に落とす |
| `RT003` | JSON の構成（`.tf.json`）か、root の中の override のファイル（`override.tf`、`*_override.tf`）が在る。検査はどちらも解釈しない | HCL（`.tf`）の元のファイルに書く |
| `RT004` | 宣言の usecase の `usecases/<名前>/` に `.tf` が無い。`management_env` の identity root に `.tf` が無い。`workload_bound` の env の workload root（`env/<env>/`）に `.tf` が無い。`required_callers` の usecase の `usecases/<名前>/` か、`except` の env の workload root に `.tf` が無い | 宣言を直す |
| `RT005` | 入力（hcl-input の JSON）の形が違う。または構文として読んだファイルの集合とトップレベルの block の数が独立の数と違う（ヒアドキュメントやブロックコメントの行頭の block の頭の形）。崩れた入力の上では、それを読む規則を評価しない | `make root-check` から起動する。行頭に block の頭の形が来ないように書く |
| `RT101` | identity root（`env/<env>/identity/`）が、宣言した usecase 以外を呼ぶ（決定3） | workload root（`env/<env>/`）から呼ぶ |
| `RT102` | 管理アカウント以外の identity root が、`control` の usecase を呼ぶ（決定3） | 管理アカウントの identity root から呼ぶ |
| `RT103` | workload root が、宣言した usecase を呼ぶ（決定4） | identity root から呼ぶ |
| `RT104` | root の module の `source` が、走査の root の中を指す相対パスのリテラルでない。呼ぶ先を判定できない | リポジトリ内の相対パスにする（層の検査の `LY201`・`LY202` も同じ入力で落ちる） |
| `RT105` | workload root が、`workload_bound` で別の env に縛った usecase を呼ぶ | 宣言した env の workload root（`env/<env>/`）から呼ぶ |
| `RT106` | `required_callers` の usecase を、`except` に無い workload root（`env/<env>/`）が、source の解決先で数えてちょうど1回呼ばない（0回・2回以上。module の名前とファイルは問わない。Terraform が構成として読まないファイル（名前が `.` で始まる、`~` で終わる、`#` で始まり `#` で終わる）の呼び出しは数えない）。その呼び出しが `count` か `for_each` を持つ。`except` がすべての workload root を外して、見る root が0件 | `module` block を1つだけ、`count`・`for_each` なしで置く |
| `RT107` | 宣言 `global_metric_alarms` の `notifier` の usecase を呼ぶ workload root の呼び出しが、入力 `input` に、参照や関数の呼び出しを含まないリテラルの真偽値を渡さない。その値が、同じ root が `usecases` のどれかを呼ぶときの true、呼ばないときの false でない（入力を渡さない呼び出しも落とす） | 宣言の usecase を呼ぶ root だけで true をリテラルで渡す |
| `RT108` | workload root が、宣言 `uncalled_usecases` の usecase を呼ぶ（Terraform が構成として読まないファイルの呼び出しは数えない）。宣言 `global_metric_alarms` の `usecases` のどれかが `uncalled_usecases` に無い | 呼び出しを外す。宣言の抜けは足す。呼ぶ必要があるなら、宣言と、その usecase の持ち手を見直す |
| `RT301` | 宣言 `shared_locals` の root のトップレベルの locals に、名前がちょうど1つでない（無い、2つ以上ある）。値が種類のリテラルでない（`env` は env の名前の文字列、`env_list` は重複の無い env の名前の空でない配列、`name_list` は重複の無い、小文字・数字・ハイフンの20文字以内の論理名の配列で空でよい。参照・関数の呼び出しを含む値はリテラルでない）。値の字面が root の間で違う（配列は順序も見る） | 宣言の root の locals を同じ字面にそろえる |
| `RT302` | 宣言 `local_arguments` の root に、名前の合う `module` block がちょうど1つでない。その引数が無いか、`local.<名前>` の参照そのもの（関数・添字・変換・リテラルを含まない）でない | 引数に local をそのまま渡す |
| `RT303` | 宣言 `retired_envs` の2つの root（`superset`・`subset`）のトップレベルの locals に、`name` の local がちょうど1つでない。値が重複の無い env の名前（英小文字で始まる英小文字・数字・ハイフン。数字だけのアカウントの ID は受けない）の配列（空でもよい）のリテラルでない（形の違う値はメッセージに出さない）。`protected_envs` の env を含む。`subset` の root の値が `superset` の root の値の部分集合でない。各 root に `data "<source.type>" "<source.name>"` がちょうど1つでないか、その block がちょうど1つの `lifecycle` の中にちょうど1つの `postcondition` を持たないか、その `condition` が `alltrue([for <変数> in local.<name> : contains(keys(jsondecode(self.<source.attribute>)), <変数>)])` の式の木（for は反復変数を1つだけ持ち、`if`・キー・`...` を持たない）で、式の中の参照が `local.<name>` と `self.<source.attribute>` だけ、でない（文字列の中の写しは block として数えない）（deployment-identity/ADR-0201 決定15） | 外す env は `superset` の root から先に足し、`subset` の root には `superset` に在る env だけを置く。`protected_envs` の env は置かない。共有の一覧の data source に、外す env がその JSON のキーに在ることを見る postcondition を置く |
| `RT401` | 払い出しの2つの usecase（宣言 `service_provisioning` の `backend`・`identity`）を呼ぶ identity root の `provision_service` が、参照や関数の呼び出しを含まない値として、宣言の `envs` の env で `true`、ほかで `false` になっていない（定数の式は hcl-input が値に畳むので、字面ではなく値を見る。deployment-identity/ADR-0003 決定9、state-backend/ADR-0002 決定10） | 宣言の env の identity root では `provision_service = true`、ほかでは `false` を書く |
| `RT402` | identity root が払い出しの2つの usecase をそれぞれちょうど1回呼ばない。宣言の `envs` の identity root で、`identity` の usecase の `service` の `bucket_names`・`key_alias_names` が同じ root の `backend` の usecase の出力 `service_bucket_names`・`service_key_alias_names` の、`backend` の usecase の `service` の `provisioning_grant` が同じ root の `identity` の usecase の出力 `service_provisioning_grant` の、ただ1つの参照でない。`service` がリテラルでない key を持つ（deployment-identity/ADR-0003 決定9、state-backend/ADR-0002 決定6） | 同じ root の出力を1回だけ参照する |
| `RT201` | root の backend が1つでない、`backend.tf` に無い、`s3` でない、`cloud` block が在る | root の `backend.tf` に `backend "s3"` を1つ置く |
| `RT202` | backend の `key` が決定7 の値（identity root は `identity/terraform.tfstate`、workload root は `workload/terraform.tfstate`）のリテラルでない | 決定7 の値を書く |
| `RT203` | `use_lockfile` が真偽値のリテラル `true` でない（無い、`false`、文字列、式）（決定8） | `use_lockfile = true` を書く |
| `RT204` | `encrypt` が真偽値のリテラル `true` でない（決定7） | `encrypt = true` を書く |
| `RT205` | `dynamodb_table` を書く（値を問わない） | 消す。lock は lock file で取る |
| `RT206` | `kms_key_id` を書く（値を問わない。決定7） | 消す。鍵は init の `-backend-config` で渡す |

## root の決め方

root はディレクトリの位置で決める。`env/<env>/` を workload root、`env/<env>/identity/` を identity root とし、その下の
`.tf` を読む。名前が `.` で始まるディレクトリと `tests` という名前の env も、位置が合えば root として読む。

`env/` の下でそれ以外の位置（`.terraform` の下を除く）に `.tf` を置くこと（決定5 の配置）と、各 root に plan・apply・
lock の解除・lock を残す job があることは、`make oidc-job-lint` が見る（ADR-0501 決定5）。

`module` の `source` は、ディレクトリと結んで `.` と `..` を字面で解いた後のパスで判定する（`lib.hcl_input.module_target`。
層の検査と同じ解き方）。解いた先が `usecases/<名前>` で、`<名前>` が宣言に在れば、その種類の usecase を呼ぶとみなす。
env の root が `usecases/<名前>` 以外（usecase の下のディレクトリ、別の root、ローカルの module、実在しない先）を呼ぶことは、
層の検査の `LY203`・`LY204` が落とす（ADR-0102 決定17）。`RT101`-`RT103`・`RT105` はその検査を通った入力を前提にする。
apply の job と Pull Request の必須検査が両方の検査を走らせることは、`make oidc-job-lint` が見る。

## 宣言

[`decl.json`](decl.json) の `root_decl` が持つ。

- `management_env`: 管理アカウントの env の名前。統制の usecase を呼べる identity root は `env/<management_env>/identity/`
  だけである
- `usecases`: usecase のディレクトリ名から、それが持つ構成物の種類（[ADR-0602](../../../docs/adr/0602-bootstrap-and-ci-authentication.md)
  決定1 の `bootstrap` か `control`）へ。identity root が呼べるのは、ここに在る usecase だけである
- `workload_bound`: usecase のディレクトリ名から、それを呼べる唯一の workload root の env の名前へ。usecase の ADR が呼び出し元を
  1つの env の workload root に限ると決めたものを置く。ほかの workload root からの呼び出しは `RT105` が、identity root からの
  呼び出しは `RT101` が落とす（ここに置く usecase は `usecases` に置けないので、identity root は呼べない）
- `required_callers`（必須）: usecase のディレクトリ名から `{"except": [<env の名前>...]}` へ。usecase の ADR がすべての workload root から呼ぶと決めたものを置く。
  `except` に無いすべての workload root がちょうど1回呼ぶことを `RT106` が見る。env の一覧を持たないので、workload root を足すと自動で対象になる。
  `except` は、usecase の README の手順が呼び出しを一時的に外す間だけ置く。
  宣言から消すか空にすると `RT106` が何も見ないので `RT001` で落とす
- `shared_locals`（必須）: 同じ字面を持つべき locals の組の、空でない配列。宣言から消すと、`RT301` が何も比べないまま通らないよう `RT001` で落とす。組の `dirs` は root のディレクトリ（2つ以上）、`names` は local の名前から値の種類
  （`env`・`env_list`・`name_list`）へ。env の下に共有の module を置けない（ADR-0102 決定17）ので、2つの root に同じ一覧を書き、その一致をここで見る。
  - log-archive の workload root と identity root が、audit-evidence の送信元の env（`config_source_envs`）を同じ字面で持つこと（deployment-identity/ADR-0201 決定15）
  - dev・stg・prd の workload root と identity root が、image-registry の repository の論理名（`image_registry_repositories`）を同じ字面で持つこと（deployment-identity/ADR-0201 決定13）
- `local_arguments`（任意。在れば空でない配列）: root の `module` の引数に local をそのまま渡すべき組。組の `dirs` は root のディレクトリ、`module` は module の名前、`argument` は引数の名前、`local` は渡す local の名前。`shared_locals` が字面の一致を見る local を、引数が変換も除外もせずに受けることを `RT302` が見る。dev・stg・prd の identity root が `deployment_identity` の `image_registry_repositories` に local をそのまま渡すこと（deployment-identity/ADR-0201 決定13）。宣言から外したときに黙って比べなくならないよう、その env の identity root のテスト（`tests/imports.tftest.hcl`）がこの宣言と `shared_locals` の組を名指して見る。workload root の側は、`image-registry` の repository のキーが local と同じ集合であることを、その env の `tests/image_registry_wiring.tftest.hcl` が見る
- `retired_envs`（省ける）: 2つの root が同じ名前の local で持つ、外す env の一覧の組。`superset` と `subset` は root のディレクトリ、`name` は local の名前、`protected_envs` はどちらの一覧にも置けない env、`source` は外す env の実在を postcondition で見る共有の一覧の data source（`data.aws_ssm_parameter.account_ids` の `insecure_value`）。log-archive の workload root（`superset`）と identity root（`subset`）が、GuardDuty の finding の所属アカウントから外す env（`guardduty_retired_envs`）を持ち、identity root の一覧が workload root の一覧の部分集合で、委任管理者の security を含まないことを `RT303` が見る（deployment-identity/ADR-0201 決定15、[`docs/setup/audit-evidence.md`](../../../docs/setup/audit-evidence.md) の 6）。宣言に無ければ `RT303` は何も見ない。実際の宣言がこの2つの root と local を名指すことは `env/log-archive/identity/tests/imports.tftest.hcl` が見る

- `global_metric_alarms`（必須）: us-east-1 にしか出ない metric の alarm を持つ usecase（`usecases`）と、その通知先を置くかを受ける usecase（`notifier`。`required_callers` の usecase）の入力の名前（`input`）。`RT107` が見る（[ops-notification/ADR-0001](../../../usecases/ops-notification/docs/adr/0001-topic-per-account-in-workload-root.md) 決定1）。宣言から消すと `RT107` が何も見ないまま通らないよう `RT001` で落とす。`input` の名前が実体とずれると、どの呼び出しも入力を渡さないとして `RT107` で落ちる
- `uncalled_usecases`（必須）: このリポジトリの workload root が呼ばない usecase の名前の配列。`RT108` が見る。us-east-1 にしか出ない metric の alarm の通知先（us-east-1 の Topic・鍵・心拍・Chatbot の購読）の持ち手はサービス基盤のリポジトリで、このリポジトリの workload root は `notify_global_metric_alarms` を true にしない。そのため、`global_metric_alarms` の `usecases`（いまは `dns-zone`）をすべて含める。`RT107` だけでは、その usecase を呼ぶ root に true を求めて通るので、抜けは `RT108` で落とす。宣言から消すと `RT108` が何も見ないまま通らないよう `RT001` で落とす

- `service_provisioning`（必須）: サービス基盤のリポジトリへ払い出す env（`envs`）と、払い出しの真偽値と名前と付与の識別子を渡し合う
  2つの bootstrap の usecase（`backend` は state-backend、`identity` は deployment-identity）。`RT401`・`RT402` が見る。宣言から消すと、
  `RT401`・`RT402` が何も見ないまま通らないよう `RT001` で落とす。`envs` の identity root の実在は `RT004` が見る

この宣言は Rego のほかに、CI の identity root の plan の入口と apply の入口の段 `ci-bootstrap-close`（`scripts/lib/bootstrapclose`）も読む。
管理アカウントの env と `bootstrap` の usecase から、立ち上げを閉じる `removed` block の `from` を解く。`bootstrap` と
`control` のほかの種類があれば、その段は読めずに落ちる。

ADR-0602 決定1 は構成物の種類を定義し、どの usecase がどれに当たるかはこの宣言が持つ。bootstrap か統制の構成物を
持つ usecase を足す変更は、同じ変更でこの宣言に足す。宣言に在って実在しない usecase は `RT004` で落ちる。

## HCL の読み方

読むのは block の種類（`module`、`terraform` の `backend` と `cloud`、`locals`、宣言 `retired_envs.source` の `data` と、その中の
`lifecycle` と `postcondition`）と、`module` の `source` と、宣言 `required_callers` の usecase を呼ぶ `module` の `count`・`for_each` の有無と、`backend` の属性と、宣言 `shared_locals` と `retired_envs` が名指す locals の
リテラルの値と、宣言 `local_arguments` が名指す module の引数の式の形と、その `postcondition` の `condition` の式の形と参照だけである。ほかの式の中の参照は読まない。リテラルでない値（補間を含むテンプレート、変数、関数の呼び出し）は、
中身を読まずにリテラルでないものとして扱い、`source` なら `RT104`、`key`・`use_lockfile`・`encrypt` なら `RT202`-`RT204`
で落とし、`shared_locals` の local なら `RT301` で、`retired_envs` の local なら `RT303` で落とす。hcl-input の JSON の形に触れるのは `root.rego` の「入力の読み方」の節と `lib.hcl_input` だけである。

## 保証しないこと

- usecase の ADR が呼び出し元を限ったのに `workload_bound` に無い usecase。どの workload root から呼んでも落ちない
- `required_callers` から usecase の行を消す変更と、`except` に env を足したまま戻し忘れること。どちらも宣言の明示の編集で、検査では落ちない（`conftest/hcl/` は code owner の review の対象）
- 宣言の正しさ。bootstrap か統制の構成物を持つのに宣言に無い usecase は、workload root から呼んでも `RT103` に当たらず、
  identity root から呼ぶと `RT101` で落ちる。各 usecase の README の責務境界と宣言の一致は機械で見ない
- init の実際の引数。`-backend-config` による `key` などの上書きは、CI と手元の `make` の init が `bucket` と `kms_key_id`
  だけを渡すこと（`scripts/aws/tf-local` のテスト）で閉じており、人が手で打つ `terraform init` は見ない
- `kms_key_id` の値が空でないこと。CI の init が state の鍵と照合した値を渡すことは `scripts/aws/tf-local` の `stateKey` と
  そのテストが見る。鍵が無い間の bootstrap の手元の init（[`docs/setup/bootstrap.md`](../../../docs/setup/bootstrap.md)
  段2-4 の `-missing sse-s3`）は鍵を渡さない
- 行頭の `module "` とトップレベルの block の頭を数える独立の経路は、ヒアドキュメントやブロックコメントの中の行も
  数える。そのときは `RT005` か `RT002` で落ちる（通す向きには壊れない）
- `RT303` の postcondition の condition の値。`RT303` は式の木の形を見て、`local.<name>` と共有の一覧の実際の値で condition が真になるかは評価しない（それは plan の postcondition が見る）
- `shared_locals` と `retired_envs` の local の字面。hcl-input は参照も関数の呼び出しも含まない定数式（`true ? ["dev"] : ["prd"]` など）を値に畳んで渡すので、`RT301`・`RT303` は畳んだ後の値を見て、配列と文字列の構文で書いたかは見ない
- 走査の root の外の `.tf`。root の外に構成ファイルを置くことは `make infra-code-gate` が落とす
