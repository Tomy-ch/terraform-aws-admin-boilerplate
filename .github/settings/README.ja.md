> このファイルは `README.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# リポジトリ設定

このディレクトリには、リポジトリ単位の GitHub 設定を JSON で格納しています（分岐のパターン、ブランチルールセット、Pull Request の gate が呼ぶ検査、usecase ごとの必須の検査、デプロイの environment、Private Vulnerability Reporting、ラベル定義）。このボイラープレートから派生したリポジトリを、Web UI をクリックして回るのではなく再現可能な形で構成するためのものです。

## 宣言と実態の突合

保護設定 —— `rulesets/`、`environments.json`、`private-vulnerability-reporting.json` —— は、宣言から適用し、実態と突き合わせます（ADR-0603 決定4-6）。判定は `scripts/repo/repo-settings` が持ちます。

| 操作 | make | 書き換えるもの | 誰が |
| --- | --- | --- | --- |
| 生成 | `repo-settings-apply` | ruleset の宣言の生成する区間（「rulesets/」）と、apply の workflow の `on.push.branches` と、印 `# branch-set: <集合>` の行 | 誰でも |
| 宣言の整合 | `repo-settings-check` | 無し | CI（required） |
| 突合 | `repo-settings-drift` | 無し（GET のみ） | 人が手元で（誰でも） |
| 適用 | `setup-branch-protection-apply` / `setup-environments-apply` / `setup-vulnerability-reporting-apply` | GitHub の ruleset / environment / Private Vulnerability Reporting | 管理者の資格情報を持つ人 |
| デプロイブランチの作成 | `setup-deploy-branch-create DEPLOY_ENV=<env>` | GitHub のブランチ（env のデプロイブランチを、デフォルトブランチの先頭から作る。在れば失敗する） | 管理者の資格情報を持つ人（[`docs/setup/bootstrap.md`](../../docs/setup/bootstrap.md) の段4 で1回） |
| デプロイブランチの確認 | `deploy-branch-exists DEPLOY_ENV=<env>` | 無し（GET のみ。env のデプロイブランチが無ければ失敗する） | 人が手元で（[`docs/setup/bootstrap.md`](../../docs/setup/bootstrap.md) の段4 の apply の前） |

- 宣言を変える Pull Request は、merge の後に管理者が適用します。例外は、線の required の context の改名です（「線の required の context の改名」）。CI は保護設定を書き込みません（ADR-0603 決定30）。適用は `make setup-repo` も呼びます。
- 突合は人が手元で実行します。保護設定は人が管理者の資格情報で守るもので、CI の定期実行で重ねて見ることはしません。適用の後と、管理画面で設定が変わったと疑うときに `make repo-settings-drift` を実行し、ずれがあれば失敗します。直すのは、宣言を実態へ寄せる Pull Request か、宣言の再適用です（ADR-0601 決定13）。
- ruleset は名前で実態と対応させます。`make setup-branch-protection-apply` は、宣言の ruleset ごとに、実在しなければ POST、ずれていれば PUT を組んで送ります。宣言に無い名前の ruleset は消さず、その名前を出すだけです。`make repo-settings-drift` はそれをずれとして報告し、人が消すか宣言へ足します。同じ名前の ruleset が実態に2件あれば、突合も適用も失敗します（適用は何も送りません）。
- 宣言に無い ruleset は `make setup-ruleset-delete-undeclared RULESET=<名前>` で消します。名前は `make repo-settings-drift` が出した宣言に無い ruleset の名前を使います。入口は、宣言に在る名前と、名前に当たる ruleset が0件か2件以上のとき、宣言の ruleset がどれも宣言どおりに実在すると確かめられないときは、何も消さずに失敗します（承認者数が少ないことでは止まりません）。管理者の資格情報で実行し、消した後に `make repo-settings-drift` で、その名前が報告されないことを確かめます。
- 適用は、宣言に無い environment を消しません。消すと secret ごと失われるためで、突合がそれを報告し、人が消すか宣言へ足します。
- **読み取りの権限の突合は ruleset の `bypass_actors` を見ません。** GitHub はこの値を ruleset への write 権限を持つ呼び出しにしか返しません（ADR-0603 決定6）。その権限が無ければ、突合は「対象外」と出力し、比べたことにはしません。`bypass_actors` が空であることは、宣言の側を `repo-settings-check` が見て、実態の側は管理者が自分の資格情報で `make repo-settings-drift` を実行したときに見ます。

## branches.json

分岐のパターンの単一宣言です（ADR-0603 決定1）。`deploy` はデプロイブランチ（固定名で保護するブランチ）の一覧、`lines` は接頭辞で表すブランチの線（`/` で終わる）を役割ごとに持ちます。保護対象は両者の和です。`revert` は apply の失敗を戻す revert のブランチの接頭辞（`/` で終わる）で、保護しません。無いか `lines` の接頭辞と重なれば `repo-settings-check` が落ちます（[`.github/workflows/README.md`](../workflows/README.md) の「apply の失敗の revert」）。

| キー | 意味 |
| --- | --- |
| `lines.release` | リリース線の接頭辞。`make base-branch` が最新を選び、`make tag-*`（タグの後）と `make branch-*` が切る線です |
| `lines.hotfix` | hotfix の線の接頭辞。`make hotfix-patch` が切る線です |
| `line_version` | 線の名前のうち接頭辞に続く版の形。受け付けるのは `v<major>.<minor>.<patch>` だけで、タグの版も同じ形です |

役割は `release` と `hotfix` の2つで、どちらも欠かせず、同じ接頭辞を持てません。

**デプロイブランチ**は、env ごとに1つ置く固定名の保護ブランチで、そこへの merge がその env への apply を起動します（ADR-0601 決定4）。リリース線（`release/*`）と hotfix の線（`hotfix/*`）は変更を集める線で、デプロイブランチを持つ env へ apply しません。`deploy` の各要素は次の形です。

```json
{ "branch": "admin", "env": "admin", "from": ["release/"] }
```

| キー | 意味 |
| --- | --- |
| `branch` | デプロイブランチの名前。保護対象に入ります |
| `env` | そのブランチの env。`deployment-identity` の env のどれかで、その env の environment の宣言を要します（`repo-settings-check` が見る）。そのブランチへの merge が apply するのは、その env の root（`env/<env>/`）と apply の job が在るときだけです |
| `from` | そのデプロイブランチが変更を受け取る線の接頭辞の一覧。各要素は `lines` のどれかで、重複できません。`env` を持つ要素だけが持ち、持つときは1つ以上が必須です |
| `release_base` | タグを打ち、新しい線を切る基点のブランチの印。宣言にちょうど1つ置きます。`env` を持つなら初期化はそれを作らず（初期のデフォルトブランチは最初のリリース線）、`make setup-deploy-branch-create` で作るまで `make tag-*`・`make branch-*` は落ちます |

- デプロイブランチへ入る Pull Request は、デフォルトブランチがその `from` の線のどれかであり、head の commit がデフォルトブランチから到達でき、merge の結果の木が head の木と一致するときだけ merge できます（ADR-0603 決定31）。これを見るのが required の `deploy-source-check-<env>` です（[`.github/workflows/README.md`](../workflows/README.md) の「apply の job」）。
- `env` を持つ要素は、`env/` の root が `deployment-identity` へ渡す `env` とちょうど対応します。`env` ごとにデプロイブランチが1つ在り、`env` を持つ要素がどれも `deployment-identity` の `env` を指すことを `repo-settings-check` が見ます。デプロイブランチの無い env は落ちます。
- `branch` の重複、`env` の重複、`lines` に無いか重複する `from`、`env` を持つ要素の空の `from`、`env` を持たない要素の `from`、`lines` の役割の欠けと役割どうしの接頭辞の重複、`v<major>.<minor>.<patch>` でない `line_version`、`release_base` が0件か2件以上であることは、`repo-settings-check` が落とします。

読み手は次のとおりです。いずれも同じ読み手（`scripts/lib/branchdecl`）を通ります。

- ここから生成するもの: ruleset の宣言の include と required の context の一覧（「rulesets/」）、environment の deployment branch policy、workflow の起動条件。apply の workflow（job の `environment:` が、`push` で起動する種別の role の `<env>-<role>` のもの。`make ci-hold-*` を走らせる lock を残す job は、同じ environment でも `workflow_dispatch` だけで起動するので数えない）の `on.push.branches` はその env のデプロイブランチ1つで、ほかの workflow は印 `# branch-set: <集合>` を持つ行を生成します（集合の一覧は [`.github/workflows/README.md`](../workflows/README.md) の「起動の方針」）。`make repo-settings-apply` が書き換え、`repo-settings-check` がずれを落とします
- 実行時に読むもの: `scripts/release/ci-gate`（gate と線の検証。base が線かデプロイブランチか、`plan_env` の env のデプロイブランチの `from`。Pull Request では base の commit と merge の結果の木から読む）、`scripts/repo/repo-settings` の `source`（`deploy-source-check`）と `deploy-branch`・`create-deploy-branch`・`deploy-branch-exists`（`make setup-deploy-branch-create`・`make deploy-branch-exists`）、`scripts/aws/apply-revert`（`revert` の接頭辞と、デプロイブランチの `from`）、`scripts/release/base-branch`（`lines.release` と `line_version`）、`scripts/release/release`（`release_base`、線の役割の接頭辞と `line_version`）、`scripts/repo/repo-setup`（`env` を持たないデプロイブランチ、`lines.release` の接頭辞、線の接頭辞）

## environments.json

デプロイの environment の宣言です。宣言は実態の environment の全集合で、宣言に無い environment が実在すれば突合が報告します —— 存在しない environment を参照した workflow は、その名前の environment を保護なしで作るためです。

| キー | 意味 |
| --- | --- |
| `name` | environment の名前。`<env>-<role>`（role は `scripts/lib/cientry` の登録簿の role）は `usecases/deployment-identity` の role の信頼条件が名指す名前の写し。`env/` の root が `deployment-identity` へ渡す `env` ごとに、その `env` を対象とする種別の role（種別が対象の env を限るなら、その env だけ）の名前が揃い、どの `env` にも当たらないか、その `env` に作らない role の `<env>-<role>` の名前が無いことを `repo-settings-check` が見る（ADR-0501 決定5 の但し書き、deployment-identity/ADR-0001 決定1）。登録簿の role と `deployment-identity` が作る role の過不足の無い一致は `lib/cientry` のテストが見る |
| `deploy_from` | `protected`（保護対象のブランチだけ）、`protected-and-pull-requests`（同 + Pull Request の ref `refs/pull/*/merge`）、`deploy-branch`（名前の env のデプロイブランチ1つだけ。`deployment-identity` の `<env>-<role>` の名前にだけ使えます）、`any`（deployment branch policy を持たない） |
| `can_admins_bypass` | 管理者による保護の迂回。`false` だけを受けます（ADR-0602 決定14） |
| `reviewers` | 承認者（ADR-0603 決定49）。記号 `"repository-owner"` の1要素の一覧 `["repository-owner"]` だけを受けます。承認者を持つ env の ops-migrate の apply の environment `<env>-ops-apply` と承認の environment `<env>-ops-approve` には必須で、ほかの environment は空の一覧も含めて持てません。デプロイブランチの merge を承認とする env（`scripts/lib/cientry` の `OpsMergeApproved`。いまは dev）の `<env>-ops-apply` は持てず、その env の `<env>-ops-approve` は宣言できません（ADR-0606 決定12） |

- パターンはこのファイルに書きません。`deploy_from` の種類から、`branches.json` を都度展開します。environment のパターンの `*` は `/` に当たらないので、`lines` は1階層（`release/*`）だけを許します。ruleset が保護する集合より狭く、許可の側は狭い方へ倒れます。
- 名前の接尾辞の role が `deploy_from` を決めます。登録簿で `pull_request` で起動する種別の role の名前は `protected-and-pull-requests` だけ、ほかの role の名前は `deploy-branch` だけを受け、`repo-settings-check` が見ます（ADR-0602 決定14）。`pull_request` で起動しない種別の environment は、保護パターンに当たる新しいブランチからは使えません。
- 新しい environment を参照する workflow は、その environment を `make setup-environments-apply` で宣言から作り、必要な secret を置いてから merge します。先に merge すると、走った workflow が GitHub に保護なしの environment を作らせます。手順は [`docs/setup/bootstrap.md`](../../docs/setup/bootstrap.md) の段5 が持ちます。
  - environment を信頼条件に持つ role を足す変更は、その environment を参照する workflow をまだ足さなくても、role が作られる前に同じ手順を行います。role の信頼条件は environment の名前で限り、ブランチの制限は environment が持つので（ADR-0602 決定14）、environment が無いまま role が在ると、その名前を workflow に書いたブランチが、保護なしの environment を GitHub に作らせて role を引き受けられます。
- 承認の environment `<env>-ops-approve` は登録簿の role を持たず、対の `<env>-ops-apply` から決まります。`deploy_from` は対と同じものだけを受け、パターンは対の env から展開します。片方だけの宣言は `repo-settings-check` が落とします。ただし、デプロイブランチの merge を承認とする env の `<env>-ops-apply` は対を持ちません。ops-migrate の承認だけの run の job が使います（ADR-0606）。
- 承認者は `reviewers` を宣言した environment だけが持ちます。
  - 適用（`make setup-environments-apply`）は、`GET /repos/{owner}/{repo}` の `owner` を読み、`type` が `User` でなければ何も送らずに失敗します。`User` なら、記号をその `id` に解き、`reviewers` を `[{"type": "User", "id": <id>}]`、`prevent_self_review` を `false` として送ります。承認者は所有者だけなので、自分の起動した run を承認できなければ誰も承認できません。
  - 突合（`make repo-settings-drift`）は、`protection_rules` の `required_reviewers` の `reviewers[].type`・`reviewers[].reviewer.id` と `prevent_self_review` を読み、承認者がちょうど所有者（`User`）1件で `prevent_self_review` が `false` であることを要求します。所有者を読めなければ失敗します。
  - ほかの environment は承認者を持たず、どの environment も待機時間を持たず、突合は実態にそれらが無いことを要求します。ADR-0601 決定7 が任意とする機構を、ops-migrate の承認のほかには使わない選択です。
  - ほかの environment に承認者を置かないのは、単独メンテナで承認できる人が自分しかいないためです。 <!-- sample:line -->
- `copilot` は Copilot coding agent が作る environment です。宣言に含め、管理者の迂回を無効にします。
- `can_admins_bypass` は GitHub の REST の文書に載っていない値です。適用はこれを送り、突合は応答の値を見ます。適用の後も突合が「迂回が有効」と報告するなら、environment の設定画面で "Allow administrators to bypass configured protection rules" を外してください。

## rulesets/

ブランチの ruleset の宣言です。保護対象の種類 —— 線の役割とデプロイブランチ —— ごとに1ファイルを置き、その対象に要るルールをすべて持たせます（ADR-0603 決定35）。2つの ruleset が同じ対象に掛かることは無いので、1つの種類を変えてもほかの種類は動きません。ファイル名から `.json` を除いたものが ruleset の `name` で、突合は ruleset をこの名前で実態と対応させます。

| ファイル | 対象（include） | required の context | `do_not_enforce_on_create` |
| --- | --- | --- | --- |
| `<線の役割>.json`（`release.json`・`hotfix.json`） | その役割の線（`<接頭辞>**/*`） | `ci-gate` | `true` |
| `<branch>.json`（デプロイブランチごとに1つ） | そのデプロイブランチ | `deploy-source-check-<env>`、`checks.json` でその env を `plan_env` に持つ検査の `contexts`、`line-gate` の順 | `false` |

ファイルは人が書きます。`make repo-settings-apply` は、include と、required の context の一覧（`integration_id` を含む）の2つの区間だけを `branches.json` と `checks.json` から生成し、この区間を手で書き換えると `repo-settings-check` が落ちます。`repo-settings-check` はあわせて次を落とします。

- `branches.json` の線の役割かデプロイブランチに、ファイルが無い。生成器は作らない。同じ区分（線かデプロイブランチ）のファイルを写し、`name` をファイル名に直してから `make repo-settings-apply` を実行する
- `name` がファイル名と違う、`deletion`・`non_fast_forward`・`pull_request`・`required_status_checks` のどれかが無い。`code_quality` は持つことを課さない —— ADR-0603 決定23 が緩めないとする規則に含まれず、裏側の機能を有効にしていなければ全 Pull Request の merge を止めるので（下の「`code_quality` は裏側の機能が先に報告している必要がある」）、宣言に置くかは人が決める
- 2つの ruleset が同じ対象を持つ、すべての ruleset の対象を合わせたものが保護対象の全集合と一致しない
- `do_not_enforce_on_create` が無いか表の値と違う、デプロイブランチの ruleset が `strict_required_status_checks_policy` を `false` と書いていない
- `rulesets/` に、宣言の ruleset のほかの `.json` が在る（適用も突合もされず、消えたはずの保護が宣言に在るように読める）
- `checks.json` の `plan_env` が、`env` を持つデプロイブランチの無い env を名指す（その plan がどこでも required にならない）
- キーに英小文字・数字・`_` のほかの文字が在る、またはキーが重複する（検査した値と GitHub へ送る値が食い違いうる）
- 下の各ルールの宣言内容（承認者数、bypass の列挙、`enforcement`・`target`、空と明示した `exclude`、`integration_id`）の欠け

各ルールの宣言内容は次のとおりです。

| ルール | 宣言している内容 |
| --- | --- |
| `deletion` | 対象ブランチを削除できない。 |
| `non_fast_forward` | 対象ブランチへの force-push を拒否する。 |
| `pull_request` | 対象ブランチへの変更は PR 経由に限る。承認 1 件、push 時に既存の承認を破棄、最終 push 後の再承認は要求しない、全レビュースレッドの解決、CODEOWNERS レビュー、帰属の無い変更への追加の承認、マージ方法は merge commit に限定（squash と rebase merge を除外。ADR-0603 決定24）。 |
| `code_quality` | GitHub の code quality ルールを `errors` 深刻度でブロックする。 |
| `required_status_checks` | 宣言したチェックがすべて成功してからマージする。各 context は `integration_id`（GitHub Actions）を持ち、Actions 以外が報告した同じ名前の status では満たせない（ADR-0603 決定34）。`repo-settings-check` が欠けを落とす。 |

### 単独メンテナのリポジトリに `pull_request` を適用する場合

GitHub では自分の PR を自分で承認できません。`required_approving_review_count: 1` かつ `bypass_actors` が空の場合、参加者がオーナー 1 人だけのリポジトリではこのルールを満たせる人間が存在せず、保護ブランチ向けの PR がすべて恒久的にマージ不能になります。それでも宣言の値は下げません（ADR-0603 決定21）。メンテナを `bypass_actors` に列挙して解決することもしません（同 決定22）。

### 実態の承認者数だけを下げる

承認できる人がいないリポジトリでは、実態の承認者数だけを人が手で下げます。宣言より少ない承認者数は ADR-0603 決定7 の例外で、`make repo-settings-drift` はほかのずれと分けて報告します（`scripts/repo/repo-settings` の `splitApprovalCount`）。宣言の値は1以上のまま変えず（決定21）、`bypass_actors` も使いません（決定22）。実態の 0 は、承認できる人が加わるまでの緩和です。加わったら手順1 を行わずに `make setup-branch-protection-apply` で宣言の値へ戻し、`make repo-settings-drift` が例外を出さないことを確かめます。

`make setup-branch-protection-apply` は、承認者数が宣言より少ない ruleset を宣言の値へ戻します。そのため、適用のたびに次を行います。

1. 適用した木で、管理者の資格情報を使い、すべての ruleset を承認者数だけ 0 にして送る。宣言のファイルは変えない。送り先は、`gh` が clone から決めるリポジトリである。適用に `REPO_SETTINGS_REPO` か `GITHUB_REPOSITORY`（両方が在れば `REPO_SETTINGS_REPO` が勝つ）で別のリポジトリを渡したなら、`{owner}/{repo}` をそれに置き換え、手順2にも同じものを渡す。出力が `rulesets/` のファイルごとに1行で、どの行も 0 で終わることを確かめる

   ```sh
   ls .github/settings/rulesets/*.json | xargs -n1 sh -c 'n=$(basename "$1" .json) &&
     id=$(gh api "repos/{owner}/{repo}/rulesets?includes_parents=false&per_page=100" \
       --jq "[.[] | select(.name == \"$n\") | .id] | if length == 1 then .[0] else error(\"not exactly one: $n\") end") &&
     jq "(.rules[] | select(.type == \"pull_request\") | .parameters.required_approving_review_count) = 0" "$1" |
     gh api -X PUT "repos/{owner}/{repo}/rulesets/$id" --input - \
       --jq "[.name, (.rules[] | select(.type == \"pull_request\") | .parameters.required_approving_review_count)] | @tsv"' sh
   ```

   GitHub の画面では、各 ruleset の「Require a pull request before merging」の「Required approvals」が同じ値に当たる
2. `make repo-settings-drift` を実行し、ずれがすべて「ADR-0603 決定7 の例外（承認者数の要件）に当たるずれ」の下に在ることを確かめる。突合はこの例外もずれに数えて失敗で終わるので、終了コードではなく、例外の外のずれが0件であることで判断する

### 線の required の context の改名

線の ruleset（`release.json`・`hotfix.json`）の required の context を報告する job を改名する Pull Request は、新しい名前だけを報告します。実態の ruleset は旧い名前を required としたままなので、先に merge して後から適用することはできません。人が merge の直前に宣言を適用します。

1. その Pull Request で、新しい context とほかのすべての検査を成功させ、線へのほかの merge を止める
2. その Pull Request の木で、管理者の資格情報を使い、線の ruleset だけを差し替える。`make setup-branch-protection-apply` は使わない。その Pull Request が変えるほかの ruleset も送り、下げた承認者数も宣言の値へ戻すためである（「実態の承認者数だけを下げる」）。実態の承認者数を下げていないなら、コマンドの `jq` の行を `cat "$1" |` に替え、どのファイルも宣言のまま送る。送り先の決まり方はその節と同じである。別のリポジトリを渡したなら、同じように `{owner}/{repo}` を置き換え、手順3にも同じものを渡す

   ```sh
   ls .github/settings/rulesets/release.json .github/settings/rulesets/hotfix.json | xargs -n1 sh -c 'n=$(basename "$1" .json) &&
     id=$(gh api "repos/{owner}/{repo}/rulesets?includes_parents=false&per_page=100" \
       --jq "[.[] | select(.name == \"$n\") | .id] | if length == 1 then .[0] else error(\"not exactly one: $n\") end") &&
     jq "(.rules[] | select(.type == \"pull_request\") | .parameters.required_approving_review_count) = 0" "$1" |
     gh api -X PUT "repos/{owner}/{repo}/rulesets/$id" --input - \
       --jq "[.name, (.rules[] | select(.type == \"pull_request\") | .parameters.required_approving_review_count)] | @tsv"' sh
   ```

3. 片方だけが成功したら、手順2 をもう一度行う。その Pull Request の木の `make repo-settings-drift` で、線の ruleset のどちらにも承認者数の例外の外のずれが無いことを確かめ、すぐにその Pull Request を merge し、merge した後の木で `make repo-settings-drift` を実行する
4. Pull Request を受け付けているほかの線のすべてに、線ごとに1つの Pull Request で改名を入れる。線の ruleset は、その役割のすべての線に一度に効き、改名の無い線は旧い名前を報告し続けるので、ほかの変更を merge できない。新しい線は release_base のデプロイブランチから切るので、切る前に改名を昇格する
5. 線宛の開いている Pull Request のそれぞれに、その線を取り込んで push する。昇格の Pull Request には何も要らない。その ruleset はこの context を required としない。走り直すだけでは、旧い merge の結果の workflow を使い続けて旧い名前を報告することがある

1回の要求が ruleset 1つの required の検査の一覧の全体を置き換えるので、required の検査が無い瞬間はありません。手順2の後に merge できなくなったら、線の木で手順2をもう一度実行して旧い名前へ戻します。

### `code_quality` は裏側の機能が先に報告している必要がある

GitHub の案内は、ruleset に Code Quality の閾値を宣言する**前に** Code Quality のワークフローが動作し PR へ結果を報告していることを確認せよ、というものです。確認しないまま宣言すると、このルールが全 PR のマージをブロックし得ます。機能の有効化はこのディレクトリの外にあるリポジトリ単位の操作なので、機能が無効なら無害だと仮定せず、適用前に確認してください。

### Required status check はその ruleset の対象の PR で報告経路を持つ必要がある

required とする context は、その赤が変更そのものについての事実であるものに限ります
（ADR-0603 決定9-11）。継承した状態を報告するチェックは入れません。固定した版の道具の
取得（TFLint の ruleset と、`providers/` の正本が固定する provider を含む）は、取得先の障害で赤になっても
再実行で消え、判定を変えません。例外は次の表の「例外」の行で、どれも required を置く ruleset をデプロイブランチの
ものに限ります。

| ruleset | required の context | 例外 |
| --- | --- | --- |
| 線（`release`・`hotfix`） | `ci-gate`。gate が `checks.json` の検査を呼んで判定する（[`.github/workflows/README.md`](../workflows/README.md) の「Pull Request の gate」） | 無し |
| デプロイブランチ（`<branch>`） | `deploy-source-check-<env>`（`<env>` はそのデプロイブランチの `env`） | ADR-0603 決定32。デフォルトブランチの名前と到達性、デプロイブランチの今の木に依り、変更に誤りが無くても赤になりうる。検査のコードと宣言は Pull Request の base の commit のものを使う。`deploy-source-check-<env>` はその宛先宛の Pull Request でだけ報告されるので、同じ head の commit のほかの宛先の結果がその宛先の required を満たさない。宛先を区別しない共通の `deploy-source-check` は required にしない（[`.github/workflows/README.md`](../workflows/README.md) の「デプロイブランチへの経路」） |
| デプロイブランチ（`<branch>`） | その env の root ごとの plan の判定（`plan-<env>-identity`・`plan-<env>-workload`） | ADR-0603 決定12-14。AWS の状態と資格情報の取得に依存し、変更に誤りが無くても赤になりうる。fork と Dependabot の Pull Request では拒否の step で失敗するので、それらは merge できない |
| デプロイブランチ（`<branch>`） | `line-gate` | ADR-0603 決定39。線への push ごとに、その commit の木で木だけで決まる検査をすべて走らせた結果で、変更の外の理由で赤になると昇格が止まる |

gate が呼ぶ検査の一覧は `checks.json` が持ちます。群に分けると次のとおりです。

| 群 | 検査（`checks.json` の `name`） |
| --- | --- |
| 検査の設定と定義 | `repo-lint`（部分は `actions-lint`・`docker-lint`・`egress-check`・`pin-actions-check`・`pin-images-check`・`pin-runners-check`・`repo-settings-check`・`md-lint`・`hygiene`・`tidy-check`）、`commitlint`、`zizmor` |
| 宣言と実体のずれ | `tool-cooldown`、`go-cooldown`、`aws-cli-signature`、`versions-check` |
| サンプルの除去 | `sample-remove-check`、`sample-remove-scan`・`sample-remove-tree`・`removed-tree-verify`（`select` が `removal`） <!-- remover:line --> |
| コードと構成 | `secret-scan`、`go-lint`、`go-test`、`terraform-gates`、`checkov`、`kics`、`semgrep`、`trivy-config` |
| plan（ADR-0603 決定12-14 の例外） | `terraform-plan-admin` |
| 合否に数えない（`required` が `false`） | `govulncheck`、`trivy-fs`、`trivy-secret`、`trivy-release-gate` |
| 合否に数えない（GitHub Code Security が要る） | `dependency-review` <!-- github-code-security:line --> |
| 合否に数えない（SonarCloud が要る） | `sonarcloud` <!-- sonarcloud:line --> |

**ruleset に context を足したら、それを報告する job がその ruleset の対象の Pull Request で必ず報告することを確かめること。**
GitHub は報告の無い check を「該当しない」とは読まず待ち続け、その pull request は恒久的に
マージ可能にならない。`make required-check-lint` がその不変条件を見ます —— 詳細は
[`.github/workflows/README.md`](../workflows/README.md) の「直接 required とする context は必ず報告される」。
gate に検査を足すときは、ruleset ではなく `checks.json` に足します。

## checks.json

<!-- remover:replace-begin -->
Pull Request の gate と線の検証が待つ検査と、その path の対応の単一の宣言です（ADR-0603 決定17・19・20）。読み手は
`scripts/lib/checksdecl` で、`scripts/release/ci-gate`（gate と線の検証の判定）、`scripts/repo/repo-settings`（`rulesets/` の required の context
の生成）、`scripts/workflow/required-check-lint`（gate と線の検証の workflow との突き合わせ）、`scripts/release/sample-remove` が
それを通して読みます。gate と線の検証は、Pull Request では base の commit と merge の結果の、線の検証では push した commit の木の
宣言を読みます。
<!-- remover:replace-with -->
<!-- = Pull Request の gate と線の検証が待つ検査と、その path の対応の単一の宣言です（ADR-0603 決定17・19・20）。読み手は -->
<!-- = `scripts/lib/checksdecl` で、`scripts/release/ci-gate`（gate と線の検証の判定）、`scripts/repo/repo-settings`（`rulesets/` の required の context -->
<!-- = の生成）、`scripts/workflow/required-check-lint`（gate と線の検証の workflow との突き合わせ）が -->
<!-- = それを通して読みます。gate と線の検証は、Pull Request では base の commit と merge の結果の、線の検証では push した commit の木の -->
<!-- = 宣言を読みます。 -->
<!-- remover:replace-end -->

| キー | 意味 |
| --- | --- |
| `name` | 検査の名前。小文字・数字・ハイフンで、重複できません。検査を呼ぶ workflow（手動の検証と、まとめる workflow）は、それを job `call-<name>` で呼びます |
| `workflow` | 検査の workflow の `.github/workflows/` の下のファイル名（`.yaml`）。手動の検証か、まとめる workflow が呼ぶなら、`workflow_call` で起動できなければなりません |
| `paths` | 変更したファイル（base と head の merge-base から head まで。rename は削除と追加に分ける）のどれかが当たれば走る path の一覧。空の配列は常に走ります。`/` で区切った segment の列で、segment は `path.Match` の形か segment 全体の `**`（0個以上の segment）だけを受けます。否定・波括弧・先頭と末尾の `/` は受けません |
| `scope` | `tree`（木だけで決まる検査）、`change`（変更の範囲で決まる検査）、`pr`（デプロイブランチの先頭のような変更の外の状態で結果が変わり、Pull Request でだけ走らせる検査。ADR-0603 決定50・51）のどれか。線の検証は `tree` で `required` が `true` の検査だけを待ちます |
| `required` | `true` なら gate の合否に数えます。`false` の検査も走らせて判定の表に載せますが、合否に数えません。省略できません |
| `plan_env` | plan の検査が plan する env。持つ検査は、base がその env のデプロイブランチの `from` の線である Pull Request でだけ走り、線の検証では走りません |
| `contexts` | `plan_env` を持つ検査だけが1つ以上持ちます。その env のデプロイブランチの ruleset（`rulesets/<branch>.json`）が直接 required とする context で、`deploy-gate-<env>.yaml` の同名の判定の job が報告します |
| `bases` | その検査が走る Pull Request の base の役割（`line`・`deploy`）。省略すると両方で走ります |
| `select` | `removal` だけを受けます。持つ検査は、`paths` ではなく、変更がサンプルの取り除きに関わるかで走ります（ADR-0603 決定17）。`paths` を空にし、`parts` と `plan_env` を持たず、`scope` が `tree` で `required` が `true` の検査に限ります。判定の入力は [`removal-scope.json`](#removal-scopejson) です <!-- remover:line --> |
| `removable` | その検査を宣言から外してよい理由。空でない1行。省略すると、その検査を外す Pull Request は gate が失敗にします。gate は base の commit の宣言の印を読むので、印を足すことと検査を外すことは別の Pull Request になります（ADR-0603 決定18） |
| `parts` | 1つの job の中で、自分の入力が変わったときだけ走る step の組（部分）の一覧。各部分は `name`（検査の名前とも他の部分の名前とも重ならない）と `paths`（意味は検査の `paths` と同じ）を持ちます。持つ検査の `paths` は部分の `paths` の和にします（どれかの部分が空なら空）。`plan_env` を持つ検査は持てません。選び方は [`.github/workflows/README.md`](../workflows/README.md) の「Pull Request の gate」 |

- 未知のキー、欠けたキー、名前の重複、形の誤った値、解釈できない path は、どの読み手でも誤りです。読み飛ばすと、その検査が「走るべきでない」と判定されて gate が黙って範囲を縮めます。検査が0件の宣言は、`ci-gate` と `required-check-lint` では合格と区別して終了コード 2 で落ちます。
- `paths` が検査の実際の入力を覆っていることは、どの検査も見ません（ADR-0603 の保証しないこと）。ただし `terraform-gates` の `scripts/lib` の部分は、`make check-paths-apply` が道具の import から導いて書き、`make check-paths-lint` が一致を確かめます。覆っていなければ gate は Pull Request でその検査を省き、`scope` が `tree` なら線の検証が線への push で走らせます。

<!-- remover:begin -->
## removal-scope.json

`checks.json` の `select` が `removal` の検査（サンプルを取り除いた後の木を検査する検査）を、gate が選ぶときの範囲です。
`make sample-remove-paths-apply` が `scripts/release/sample-remove` の manifest と取り除く道具の import から書き、
`make sample-remove-check` が字面の一致を確かめます。手で書き換えません。読み手は `scripts/lib/removaltouch` で、
`scripts/release/ci-gate` が base の commit の宣言を読みます（base の `checks.json` が `select` の検査を持たないときだけ、Pull Request の木の宣言）。

| キー | 意味 |
| --- | --- |
| `namespaces` | 取り除きの印の名前空間 |
| `terms` | 取り除く対象の名前（領域の名前・消すパス・外す検査の名前） |
| `paths` | 変えると取り除きに関わるファイル（消すパス、取り除く道具とそれが import する `scripts/lib` の package、取り除きが書き換える宣言） |

gate は、変更したファイルが次のどれかに当たれば、変更が取り除きに関わるとします（ADR-0603 決定17）。

- 変更した行が、`namespaces` の印の区間の中にあるか、印から3行以内にある（merge-base と head の両方の版で照らす）
- 印の行を足したか、消した
- `paths` に当たる
- 足した行が、`terms` のどれかを大文字小文字とハイフン・アンダースコアの違いを問わずに含む

印を解釈できないファイルと、行の差分を取れないファイルの変更は、関わるものとします。差分を読めないときは gate が失敗します。
関わらない変更で省いた検査は、線の検証が線への push で走らせます。

<!-- remover:end -->
## release-checks.json

管理側の usecase ごとの必須の検査の宣言です。読み手は `scripts/lib/releasecheckdecl` で、`scripts/workflow/release-checks-lint`（木との突き合わせ）がそれを通して読みます。usecase・検査・Policy の package のそれぞれを、対象か、理由を付けた対象外のどちらかに振ります。

| キー | 意味 |
| --- | --- |
| `common_checks` | すべての対象の usecase に当たる検査（`checks.json` の `name`）。結果はリポジトリ全体の1つの単位で、usecase ごとの結果ではありません。線の検証が走らせる検査（`scope` が `tree` で `required`、`plan_env` を持たない）だけを置けます。空にできません |
| `other_checks` | 線の検証が走らせる検査のうち、usecase の Terraform を検査しないものと、その理由 |
| `common_packages` | usecase を問わず、入力に在る resource の全体に掛かる Policy の package。結果は入力ごとの1つの単位で、特定の usecase の plan が検査された証跡としては読みません。どの入力（reference・env の mock・CI の plan）に掛かるかは、package ごとに [`conftest/plan/README.md`](../../conftest/plan/README.md) が持ちます |
| `usecases` | 対象の usecase（`usecases/` の下のディレクトリの名前）ごとに、その usecase の構成物を宣言の address か型で見る Policy の package（`packages`、空にできない） |
| `excluded_usecases` | 対象外の usecase と、その理由 |
| `excluded_packages` | 対象外の package と、その理由 |

- 未知のキー、欠けたキー（空なら `[]` か `{}` と書く）、同じ object の中の重なるキー、空の名前と理由、重複、1つの名前を2つの側に置くことは、読み手で誤りです。
- `make release-checks-lint`（`make actions-lint` が呼ぶ）は、次を落とします。
  - `usecases/` の下のディレクトリ、線の検証が走らせる検査、`conftest/plan` の規則を持つ package のうち、どちらの側にも無いもの
  - 宣言に在るのに木に無いもの
  - env の root から module の source に名指されない対象の usecase
  - 走査が何も見なかったとき（`usecases/` の下にディレクトリが無い、env に usecase の呼び出しが無い）は、違反と区別して終了コード 2 で落ちます。
- plan の検査（`plan_env` を持つ検査）は、線の検証で走らないので置けません。

## private-vulnerability-reporting.json

Private Vulnerability Reporting を有効にするかの宣言です。[`SECURITY.md`](../../SECURITY.md) が脆弱性の報告の経路として案内する機能で、保護設定の1つとして宣言から適用し、突き合わせます。

| キー | 意味 |
| --- | --- |
| `enabled` | 有効にするなら `true`。`true` か `false` のどちらかで、省略と `null` は `repo-settings-check` が落とします |

- GitHub はこの機能を公開のリポジトリにだけ提供します。公開でないリポジトリは `false` を宣言し、`SECURITY.md` の報告先を差し替えます。`true` のままなら、適用は何も送らずに失敗し、突合はずれとして報告します。
- `false` を宣言した公開でないリポジトリでは、突合はこの機能の実態を読まず、「対象外」と出力します。
- 突合がこの機能の実態を読めなかったときは、ruleset と environment の結果を出したうえで失敗します。読めなかったものを対象外に数えません。

## labels.json

`make setup-labels-create` が作成するラベル定義（`name` / `description` / `color`）です。`make setup-repo` は先に `make setup-labels-delete-all` を実行するため、このファイルは GitHub が既定で作るラベルへの追加分ではなく、意図するラベル集合そのものです。Dependabot が Pull Request に付けるラベルは `.github/dependabot.yml` の各 ecosystem の `labels:` で名指し、このファイルにも載せます。名指したラベルがこのファイルにあること（大文字小文字を区別しない）は `make repo-settings-check` が検査します。宣言の形（0件でない、`name` が空でない、`color` が `#` を付けない6桁の16進、名前が大文字小文字を区別せずに重複しない）は、`make repo-settings-check` と、`make setup-labels-delete-all`・`make setup-labels-create` が GitHub に書く前に、同じ検査で検めます。`description` を省いたラベルは、既存のラベルの説明も空に書き換えます。
