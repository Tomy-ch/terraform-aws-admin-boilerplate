> このファイルは `SKILL.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。スキル（役）としては読み込まれません。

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
`make graphify-source-branch` は同じ `GRAPHIFY_BRANCH` を受け取り、グラフを取得せずに取得元となる公開ブランチ名だけを出す。

- 出力の「取得元」のブランチが作業のベースと一致するかを確かめ、違えば `GRAPHIFY_BRANCH` で指定し直す。
- 共有グラフは「生成元の commit」の木の構造を表す。その commit と `HEAD` の関係を「鮮度」の行で読み、答える前に表のとおりに対応する。
  答えには、使ったグラフの commit と鮮度を記す。

  | 「鮮度」 | `HEAD` との関係 | すること |
  | --- | --- | --- |
  | `一致` | 同じ commit | そのまま使う |
  | `古い` | グラフが `HEAD` より前 | 差分に関わるコードを読む |
  | `先行` | `HEAD` に無い変更がグラフに含まれる | ベースを取り込むか、手元でグラフを作る |
  | `分岐` | 両方に相手に無い変更がある | 手元でグラフを作る |
  | `不明` | commit が手元の履歴に無い、履歴が浅いなど、手元の履歴と比較できない | `git fetch`（浅い clone では `git fetch --unshallow`）してからグラフを取り直す。それでも `不明` なら答えに記す |

  未コミットの変更は共有グラフに含まれず、鮮度にも数えない。
- artifact が無いか失効しているときは、前の実行へ遡り、飛ばした実行ごとに「飛ばした実行」の行が出る。
  この行があれば、使ったグラフが以前の公開分であることを答えに記す。
- 取得が止まったら、出力をそのまま伝えて止まる。別のブランチを選ばず、検査を回避しない。
  主に、取得元が決まらない（detached HEAD、PR が2件以上、循環、公開ブランチに届かない）、共有グラフが残っていない、
  1つの起動の種類で100件の実行を読んでもグラフが見つからない（「読み切れず」）、生成元の情報が不正か、
  選んだ実行やグラフと合わない（「食い違います」「形ではありません」）、`gh` の認証が無いときに止まる。
- 取得先は `tmp/graphify/shared/<artifact の ID>/` で、出力が示す `GRAPH=` を付けて問う。

手元の変更を含めて問うときは、用意済みの実行環境に合わせて、どちらか一方でグラフを作る。

| 実行環境 | コマンド |
| --- | --- |
| コンテナ（既定） | `make ai-graphify-update` は `python_tools` イメージで実行する |
| ホスト | `make ai-graphify-update RUNNER_MODE=host` は uv と Python で lockfile から `tmp/python-tools/venv` へ同期して実行する |

リポジトリ全体を `--code-only` で抽出する。`.gitignore` が除外する `tmp/` などは読まない。
`tmp/graphify/graphify-out/` に `graph.json`、解析の補助ファイル、AST のキャッシュができる。
変更が無ければキャッシュを再利用する。`tmp/graphify/` はコミットしない。消しても次の `make graphify-update` で作り直せる。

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

- グラフが無ければ、先に `make graphify-update` か `make graphify-fetch` を実行するよう求めて失敗する。
- 名前が曖昧で graphify が終了コード 3 と候補を返したら、`source_file` で対象を見分け、候補を1つ選んで問い直す。
- 幅優先でたどった結果から、ノードの `source_file` と `source_location`（`L<行>`）を引く。
  **元の `.tf` の該当箇所を開き、定義や参照を確かめて引用する。** グラフだけで断定しない。

## 対象外

次を求められたら、このリポジトリでは使わないことを伝えて止まる。

- API key と外部送信を伴う LLM 抽出（意味の辺、community の命名）
- install / uninstall、エージェントや git hook への組み込み、watch
- wiki・Obsidian・Neo4j などへの書き出し、MCP サーバ、リポジトリの clone、グローバルのグラフ
