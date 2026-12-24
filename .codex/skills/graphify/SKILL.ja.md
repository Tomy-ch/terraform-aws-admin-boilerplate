---
name: graphify
description: >-
  Build, or fetch the CI-published graph for the work's base branch, and query a Terraform knowledge graph to locate definitions, trace references and module inputs, or map dependencies before a refactor (「構成をグラフにして」「この resource の参照元は？」). Requires the tools container or host uv and Python. Use $repo-truth for general repository facts. Never infer safety or non-use from the graph.
---

# Graphify

Terraform の構成を AST だけで知識グラフにし、定義や参照をたどる。PyPI の `graphifyy` の版は
`mise.toml` が宣言し、依存は `python/pylock.graphify.toml` が固定する。抽出にも問い合わせにも
LLM を使わず、API key を求めない。利用者には日本語で報告する。

**グラフは読解の補助であり、必須の検査には含めない**（`AGENTS.md` の制約3）。
動的な式、`for_each` の展開、外から渡る値は抽出器が拾えないことがある。辺が無いことから
依存の不在・未使用・安全性を断定しない。安全性や未使用については `terraform validate`、
TFLint、Policy Test などの検査が実際に示した範囲で答える。外部 Terraform module への依存は
[ADR-0205](../../../docs/adr/0205-module-dependency-policy.md) が禁じており、グラフでは遵守を確認できない。
リポジトリ全般の事実を問われたら `$repo-truth` を案内する。

## 1. 共有グラフを取得するか、グラフを作る

作業のベース（Pull Request の base）の構造を問うときは、CI が公開ブランチごとに作った共有グラフを
`make graphify-fetch` で取る。取得元は作業ブランチ、open な PR の base の連鎖、`origin` の追跡先の順に決まり、
`GRAPHIFY_BRANCH=<公開ブランチ>` で明示できる。

- 出力の「取得元」のブランチが作業のベースと一致するかを確かめ、違えば `GRAPHIFY_BRANCH` で指定し直す。
- 出力の「生成元の commit」を調べている commit と照らす。それより後の変更と未コミットの変更は入っていない。
  答えるときは、どの commit のグラフを使ったかを述べる。
- 判定が止まったとき、共有グラフが無いか失効したとき、`gh` の認証が無いときは、出力を示して止まる。
  別のブランチを推測して選ばない。
- 取得先は `tmp/graphify/shared/<artifact の ID>/` で、出力が示す `GRAPH=` を付けて問う。

手元の変更を含めて問うときは、用意済みの実行環境に合わせて、どちらか一方でグラフを作る。

| 実行環境 | コマンド |
| --- | --- |
| コンテナ（既定） | `make ai-graphify` は `python_tools` イメージで実行する |
| ホスト | `make ai-graphify RUNNER_MODE=host` は uv と Python で lockfile から `tmp/python-tools/venv` へ同期して実行する |

リポジトリ全体を `--code-only` で抽出する。`.gitignore` が除外する `tmp/` などは読まない。
`tmp/graphify/graphify-out/` に `graph.json`、解析の補助ファイル、AST のキャッシュができる。
変更が無ければキャッシュを再利用する。`tmp/graphify/` はコミットしない。消しても次の `make graphify` で作り直せる。

**作成に失敗したら報告して止まる。** 修復も別経路での再試行もしない。

| 出力 | 考えられる原因 | 利用者へ伝えること |
| --- | --- | --- |
| host で uv・Python が PATH に無い、または Python の版が宣言と違う | 必要な道具や版が揃っていない | `make setup-host-tools-install` が導入する道具であること |
| host で lockfile の同期に失敗、または container でイメージを組めない | 宣言とのずれ、ハッシュ不一致、取得失敗 | 該当行をそのまま示し、`make py-lock-check` で lockfile を照合できること |
| container で Docker に接続できない | コンテナの経路が使えない | `RUNNER_MODE=host` の経路があること |

自分で install しない。`pip install`、`uv tool install`、`pipx`、道具の `install` サブコマンドも使わない
（`AGENTS.md` の *道具の導入*）。

## 2. 問いを組み、元の定義を確かめる

問い合わせの前と結果を解釈する前に、`.claude/skills/graphify/references/terraform-vocabulary.md` で
ノード名と辺の向きを確認する。作成時と同じ実行環境を使い、`Q` に自然文かノード名を渡す。

```sh
make graphify-query Q='aws_s3_bucket.this を参照しているもの'
make graphify-query GRAPH=tmp/graphify/shared/<ID>/graph.json Q='...'
```

- グラフが無ければ、先に `make graphify` か `make graphify-fetch` を実行するよう求めて失敗する。
- 名前が曖昧で graphify が終了コード 3 と候補を返したら、`source_file` で対象を見分け、候補を1つ選んで問い直す。
- 幅優先でたどった結果から、ノードの `source_file` と `source_location`（`L<行>`）を引く。
  **元の `.tf` の該当箇所を開き、定義や参照を確かめて引用する。** グラフだけで断定しない。

## 対象外

次を求められたら、このリポジトリでは使わないことを伝えて止まる。

- API key と外部送信を伴う LLM 抽出（意味の辺、community の命名）
- install / uninstall、エージェントや git hook への組み込み、watch
- wiki・Obsidian・Neo4j などへの書き出し、MCP サーバ、リポジトリの clone、グローバルのグラフ
