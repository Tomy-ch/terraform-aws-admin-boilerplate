---
name: graphify
description: >-
  Build a knowledge graph of this repository's Terraform (resources, data sources, variables, locals, outputs, module calls and the references between them) with `make graphify`, or fetch the graph CI published for the work's base branch with `make graphify-fetch`, then answer structural questions from it with `make graphify-query` — which resource reads which variable, what a module call wires in, what depends on what, where a symbol is defined. The extraction is AST-only and calls no LLM, and the output lives under `tmp/graphify/`. Use it when someone asks to map or explore the Terraform structure, trace how a value flows between blocks or modules, or wants a dependency overview before a refactor — 「構成をグラフにして」「この resource はどこから参照されている？」「module の依存を見たい」「graphify」. It assumes the tool is already set up (uv, Python and the lockfile's venv on the host, or the tools container) and reports and stops if it is not; it never installs anything. Do NOT use it as evidence that something is safe or unused — it is a reading aid, not a gate (deterministic checks are `terraform validate` / TFLint / the policy tests) — and do NOT use it to establish what the repository currently does in general (`/repo-truth`).
---

# Graphify

Terraform の構成を、AST だけで知識グラフにして読むためのスキル。道具は `graphifyy`（PyPI）で、版の正本は
`mise.toml`、依存は `python/pylock.graphify.toml` が固定する。

**このグラフは読む助けであって、検査ではない。** 必須の検査の経路には載せていない（`AGENTS.md` の制約3）。
グラフに辺が無いことを「依存が無い」「使われていない」の根拠にしない —— 抽出器が読めない書き方
（動的な式、`for_each` の展開、外から渡る値）は辺にならない。安全性や未使用の主張は、決定的な検査
（`terraform validate`・TFLint・Policy Test）の出力で述べる。

利用者への報告はすべて日本語で書く。

## 手順

### 1. 共有グラフを取得するか、手元で作る

作業のベース（Pull Request の base）の構造を問うなら、CI が公開ブランチごとに作った共有グラフを取る。

```sh
make graphify-fetch                                  # 作業ブランチ → open な PR の base の連鎖 → origin の追跡先 の順に公開ブランチを探す
make graphify-fetch GRAPHIFY_BRANCH=release/v1.0.0   # 取得元を明示する（作業のベースと違う線を読むとき、判定が止まったとき）
```

- 出力の「取得元」のブランチが作業のベースと一致することを確かめる。違えば `GRAPHIFY_BRANCH` で指定し直す。
- 出力の「生成元の commit」を、調べている commit と照らす。共有グラフはその commit の木の構造であり、それより後の
  変更と手元の未コミットの変更は入っていない。答えるときに、どの commit のグラフを使ったかを述べる。
- 判定が止まった（detached HEAD、PR が2件以上、循環、公開ブランチに届かない）・共有グラフが無いか失効した・`gh` の
  認証が無いときは、出力をそのまま伝えて止まる。別のブランチを推測して選ばない。
- 取得先は `tmp/graphify/shared/<artifact の ID>/`。出力が示す `GRAPH=` を付けて問う（手順 2）。

手元の変更を含めて問うなら、手元で作る。

```sh
make ai-graphify                      # RUNNER_MODE=container（既定）—— python_tools のコンテナで実行
make ai-graphify RUNNER_MODE=host     # ホストの uv と Python で、lockfile から tmp/python-tools/venv へ同期して実行
```

- 入力はリポジトリ全体で、`.gitignore` が外すもの（`tmp/` ほか）は読まない。
- 出力は `tmp/graphify/graphify-out/` の下（`graph.json`、解析の補助ファイル、AST のキャッシュ）。
  コミットしない。
- LLM を呼ばない（`--code-only`）。API key を求めない。
- 既に `graph.json` があり、変更が無ければキャッシュから速く終わる。

**落ちたら、そこで止まって報告する。** 直したり、別の入れ方を試したりしない。

| 出力 | 意味 | 利用者へ伝えること |
| --- | --- | --- |
| uv・Python が PATH に無い、Python の版が宣言と違う（host） | ホストの道具が未導入 | `make setup-host-tools-install` が入れる道具であること |
| lockfile の同期が落ちた（host）・イメージが組めない（container） | lockfile と宣言のずれ、ハッシュの不一致、取得の失敗 | 出力の該当行をそのまま。`make py-lock-check` で lockfile を照らせること |
| Docker に繋がらない（container） | コンテナの経路が使えない | `RUNNER_MODE=host` の経路があること |

**自分で install しない。** `pip install`、`uv tool install`、`pipx`、道具の `install` サブコマンドは
どれも使わない（`AGENTS.md` の *道具の導入*）。

### 2. 問う

```sh
make graphify-query Q='aws_s3_bucket.this を参照しているもの'
make graphify-query GRAPH=tmp/graphify/shared/<ID>/graph.json Q='...'   # 取得した共有グラフへ問う
```

- `Q` は自然文でも、ノードの名前（下の語彙）でもよい。グラフを幅優先でたどった結果が返る。
- 名前が曖昧なときは終了コード 3 で候補が返る。候補から1つを選んで問い直す。
- グラフが無ければ `make graphify` か `make graphify-fetch` を先に走らせるよう求めて落ちる。

答えるときは、グラフの答えを**元の `.tf` で確かめてから**述べる。ノードは `source_file` と
`source_location`（`L<行>`）を持つので、そこを開いて引用する。グラフだけを根拠に断定しない。

### 3. 語彙を読む

ノードの名前と辺の種類が何を表すかは [`references/terraform-vocabulary.md`](references/terraform-vocabulary.md)
が持つ。問いを組む前と、答えを解釈する前に読む。

## このスキルが扱わないもの

道具には他の機能もあるが、このリポジトリでは使わない。求められたら、使わないことを伝えて止まる。

- LLM を呼ぶ抽出（意味の辺、community の命名）—— API key と外部への送信を伴う
- 道具の install / uninstall、エージェントや git hook への組み込み、watch
- wiki・Obsidian・Neo4j などへの書き出し、MCP サーバ、リポジトリの clone、グローバルのグラフ

## 注意

- グラフに外部の Terraform module への辺が無いことを、外部 module に依存していない根拠として述べない。
  外部 module への依存を禁じているのは ADR-0205 であり、グラフはそれを確かめる手段ではない。
- `tmp/graphify/` は作業用の置き場で、消してよい。消したら次の `make graphify` が作り直す。
