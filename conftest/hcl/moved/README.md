# 内部の resource address の変更の移行手段

[ADR-0202](../../../docs/adr/0202-internal-topology-as-implementation-detail.md) 決定6（内部の resource address の変更は、
`moved` block 等の移行手段を同じ変更で提供する）を、HCL のソースで検査する（同 ADR の検証方法の Static Analysis。
[ADR-0501](../../../docs/adr/0501-development-tooling-composition.md) 決定5 がソースの構造の規約として Conftest に割り当てる）。
何を求めるかは ADR が持ち、ここには再掲しない。

起動は `make moved-check` で、CI では `terraform-gates.yaml` の `tf-lint`（Pull Request の gate・線の検証・定期の検証が
呼ぶ）が走らせる。

| 段 | make | 判定するもの |
| --- | --- | --- |
| Rego のテスト | `moved-verify` | 各 deny の ID が違反と非違反のテストを持ち、テストがすべて走って通ったこと（`infra-code-gate rego-tests`） |
| 検査 | `moved-detect` | 検査する commit の最初の親の木（`scripts/moved-check base` が手元の commit から取り出す）と HEAD の木のそれぞれを `scripts/hcl-input` と `scripts/hcl-tally` で読み、`scripts/moved-check bundle` が親の木を data の `moved_base` へまとめ、HEAD の木を input にして掛ける。評価した規則の数を `moved.rego` の `deny contains` の数と突き合わせる（`tf-local policy-result`） |

## 比べるもの

- 宣言: `usecases`・`modules`・`env` の `.tf` の、`resource "<型>" "<名前>"` と `module "<名前>"` の block（ディレクトリごと、key を除いた address の単位）
- 消えた宣言: 親の木のディレクトリ D に在り、HEAD の木の同じ D に無いもの
- 覆うもの: HEAD の木の `moved`・`removed` の `from`（属性と添字の traversal。添字は外して宣言の単位にする）が、消えた宣言 a を前に持つ（a そのものか、`a.` で始まる）とき
  - D の中の `from`
  - D を呼ぶ module（その `module "m"` の source が D に解ける）の中の、`module.m.` を前に足した address の `from`。呼び手が複数なら、そのすべてに要る。呼び手は4段まで辿る
  - D の呼び出しが HEAD の木から消えていれば、親の木の呼び出しで呼び手を決める

## 失敗の読み方

| ID | 意味 | 直し方 |
| --- | --- | --- |
| `MV001` | `data.moved_base` が無いか、形が崩れているか、独立の数え（hcl-tally）と食い違う | `make moved-check` から起動する |
| `MV002` | 親の木の `usecases`・`modules`・`env` に、比べる宣言が1つも無い（取り出しの範囲が空） | 取り出しを確かめる |
| `MV005` | HEAD の木の入力（hcl-input の JSON）の形が崩れているか、独立の数えと食い違う | `make moved-check` から起動する |
| `MV101` | 消えた宣言を覆う `moved` か `removed` が、D にも、そのすべての呼び手にも無い | 同じ変更に `moved { from = <古い address>  to = <新しい address> }` か、意図した削除なら `removed { from = <古い address> }` を置く |
| `MV102` | `moved`・`removed` の `from` を、属性と添字の traversal として読めない（文字列、splat など） | `from` を traversal で書く |

## 保証しないこと

- `for_each`・`count` の key の集合の変更（宣言が同じで instance の key だけが変わるもの。`count` から `for_each` への切り替えを含む）。HCL から key の集合が決まらないことがある
- `data` の宣言と、`tests`・`reference` の木（state を持たない）
- `moved` の `to` が正しい先を指すこと
- 比べる相手は検査する commit の最初の親なので、`moved` を足した変更が線へ入った後、まだその変更を apply していないデプロイブランチ（env）が在る間に、後の変更でその `moved` を消しても落ちない（親の木に古い宣言が無い）。その env の昇格は、古い address の削除と新しい address の作成になる
- 呼び手を4段より深く辿る構成
