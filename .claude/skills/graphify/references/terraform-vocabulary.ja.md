> このファイルは `terraform-vocabulary.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# Terraform の語彙

`make graphify-update` が作るグラフ（`tmp/graphify/graphify-out/graph.json`）の、ノードの名前と辺の種類の読み方。
抽出は tree-sitter の HCL の AST で行い、LLM を使わない。

## ノード

ノードの `label` が、Terraform のアドレスに近い形で種類を表す。

| `label` の形 | 表すもの |
| --- | --- |
| `<type>.<name>`（例 `aws_s3_bucket.this`） | `resource` ブロック |
| `data.<type>.<name>` | `data` ブロック |
| `var.<name>` | `variable` ブロック |
| `local.<name>` | `locals` の1項目 |
| `output.<name>` | `output` ブロック |
| `module.<name>` | `module` の呼び出し |
| `Terraform module: <dir>` | 呼び出された module のディレクトリ（`module_source` の行き先） |

どのノードも次を持つ。

- `source_file` —— 定義している `.tf` のパス（抽出の起点からの相対）
- `source_location` —— 定義の先頭の行（`L<行>`）
- `attributes` —— ブロックの引数のうち、AST から字面で読めたもの（式は文字列のまま）

`*.tftest.hcl` は読むが、シンボルを持たないので、ほとんどノードにならない。

## 辺

| `relation` | 向き | 表すもの |
| --- | --- | --- |
| `references` | 参照する側 → 参照される側 | 式の中の参照（`aws_s3_bucket.this.id`、`var.x`、`local.y`、`module.m.out`） |
| `contains` | ファイルやまとまり → ブロック | そのブロックがどこに書かれているか |
| `depends_on` | 書いた側 → 名指された側 | `depends_on` 引数で明示した順序 |
| `module_source` | `module.<name>` → `Terraform module: <dir>` | module の呼び出しと、その `source` のディレクトリ |

## 読むときの限界

- 辺になるのは、字面に現れた参照だけである。`for_each`・`count` の展開、`dynamic` ブロックの中身、
  文字列から組み立てた名前、外から渡る値は辺にならないか、展開前の1本になる。
- 辺が無いことは、依存が無いことを意味しない。使われていない・安全だ、の根拠にしない。
- 抽出の起点はリポジトリ全体なので、同じ名前のブロック（各 module の `aws_s3_bucket.this` など）が
  別々のノードとして並ぶ。どれかは `source_file` で見分ける。
