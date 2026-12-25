> このファイルは `README.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# 内部の resource address の変更の移行手段

[ADR-0202](../../../docs/adr/0202-internal-topology-as-implementation-detail.md) 決定6（内部の resource address の変更は、
`moved` block 等の移行手段を同じ変更で提供する）を、HCL のソースで検査する（同 ADR の検証方法の Static Analysis。
[ADR-0501](../../../docs/adr/0501-development-tooling-composition.md) 決定5 がソースの構造の規約として Conftest に割り当てる）。
何を求めるかは ADR が持ち、ここには再掲しない。

起動は `make moved-check` で、CI では `terraform-gates.yaml` の `tf-lint`（線への Pull Request・線への push・定期の検証で
走る）が、`moved-verify` を `make tf-static-check` の組の中で、`moved-detect` を別の step で走らせる。

| 段 | make | 判定するもの |
| --- | --- | --- |
| Rego のテスト | `moved-verify` | 各 deny の ID が違反と非違反のテストを持ち、テストがすべて走って通ったこと（`infra-code-gate rego-tests`） |
| 検査 | `moved-detect` | 検査する commit の最初の親の木（`scripts/terraform/moved-check base` が手元の commit から取り出す）と HEAD の木のそれぞれを `scripts/terraform/hcl-input` と `scripts/terraform/hcl-tally` で読み、`scripts/terraform/moved-check bundle` が親の木を data の `moved_base` へまとめ、HEAD の木を input にして掛ける。評価した規則の数を `moved.rego` の `deny contains` の数と突き合わせる（`tf-local policy-result`） |

## 比べるもの

- 宣言: `usecases`・`modules`・`env` の `.tf` の、`resource "<型>" "<名前>"` と `module "<名前>"` の block（ディレクトリごと、key を除いた address の単位）。module のディレクトリの直下の `tests`・`reference` と、Terraform が構成として読まないファイル（名前が `.` で始まる、`~` で終わる、`#` で始まり `#` で終わる）は見ない
- 消えた宣言: 親の木のディレクトリ D に在り、HEAD の木の同じ D に無いもの（address を a とする）
- 覆うもの（HEAD の木の `moved`・`removed` の `from`。添字の無い address だけを数える。添字つきの `from` は1つの instance を移すだけなので、宣言を覆わない）
  - `from` が a と同じ address（`moved` でも `removed` でもよい）
  - `removed` の `from` が a の祖先の module（たとえば `from = module.m` が `module.m.aws_x.a` を覆う）
  - `moved` の `from` が a の祖先の module のとき、`to`（`module.<名前>` の段の並び）と a の残りの module の段を HEAD の木の呼び出しで辿った先のディレクトリに、a の残りの宣言が在るか、それを `from` に名指す `moved` か `removed` が在る（移った先に無い宣言は、別に `removed` が要る）。途中のディレクトリでも、そこから見た残りの address を `from` に名指すものを数える。`to` と残りの module の段は、それぞれ4段まで辿る。同じ呼び出しの名前に行き先が2つ以上ある（override のファイルなど）ときは辿らず、覆わない
- 退役した env の root: 消えた宣言のディレクトリ D が env の root（`env/<env>` か `env/<env>/identity`）で、HEAD の木に D の下のファイルが1つも無く、`<env>` がデプロイブランチの宣言（`.github/settings/branches.json` の `deploy`）の `env` に無いとき（宣言は `scripts/terraform/moved-check envs` が `lib/branchdecl` で読み、env の集合を data の `deploy_envs` へ渡す）、D の宣言は覆うものを求めない
- 探す場所: D の中と、D のすべての呼び手。呼び手は、親の木で D を source に解く module の呼び出し（`tests`・`reference`・Terraform が読まないファイルの呼び出しを除く）で、`module.<呼び出しの名前>.` を前に足した address で探す。呼び手は4段まで辿る
- 範囲の確かめ: 2つの木のそれぞれに `usecases`・`modules`・`env` の `.tf` が在り、`resource` は label が2つ、`module` は1つであること

## 失敗の読み方

| ID | 意味 | 直し方 |
| --- | --- | --- |
| `MV001` | `data.moved_base` が無いか、形が崩れているか、独立の数え（hcl-tally）と食い違う。親の木の `resource`・`module` の label の数が違う | `make moved-check` から起動する |
| `MV002` | 親の木の `usecases`・`modules`・`env` に、比べる宣言が1つも無い。どちらかの木に `usecases`・`modules`・`env` のどれかの `.tf` が無い（走査の root の欠け） | 取り出しと走査の root を確かめる |
| `MV005` | HEAD の木の入力（hcl-input の JSON）の形が崩れているか、独立の数えと食い違う。HEAD の木の `resource`・`module` の label の数が違う | `make moved-check` から起動する |
| `MV003` | 退役を確かめる env の集合（`data.deploy_envs`）が無いか、空か、env の形でない要素を持つ。消えた root が無くても落とす | `make moved-check` から起動する。宣言を直す |
| `MV101` | 消えた宣言を覆う `moved` か `removed` が、D にも、そのすべての呼び手にも無い | 同じ変更に `moved { from = <古い address>  to = <新しい address> }` か、意図した削除なら `removed { from = <古い address> }` を置く |
| `MV102` | `moved`・`removed` の `from` を、属性と添字の traversal として読めない（文字列、splat など） | `from` を traversal で書く |

## 保証しないこと

- `for_each`・`count` の key の集合の変更（宣言が同じで instance の key だけが変わるもの。`count` から `for_each` への切り替えを含む）。HCL から key の集合が決まらないことがある
- `data` の宣言と、`tests`・`reference` の木（state を持たない）
- `moved` の `to` が正しい先を指すこと（祖先の module の `moved` で、移った先の宣言を確かめる場合を除く）
- 1つの instance ずつ移す `moved`（添字つきの `from`）で、すべての instance を移したこと。宣言を覆うのは、添字の無い `from` だけである
- 比べる相手は検査する commit の最初の親なので、`moved` を足した変更が線へ入った後、まだその変更を apply していないデプロイブランチ（env）が在る間に、後の変更でその `moved` を消しても落ちない（親の木に古い宣言が無い）。その env の昇格は、古い address の削除と新しい address の作成になる
- 呼び手を4段より深く辿る構成
- 退役した env の root の state の行き先。root のディレクトリと宣言の env を一緒に消した変更は、その root の state を Terraform で移さず、その env のアカウントと一緒に捨てる前提で通る
