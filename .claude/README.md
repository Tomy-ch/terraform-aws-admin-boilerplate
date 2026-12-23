# `.claude/`

このリポジトリで Claude Code が読む設定を置く。リポジトリの規約は [AGENTS.md](../AGENTS.md) が持ち、ここには
置き場と、Claude で道具を使うときの運用だけを書く。

## 置き場

| パス | 中身 |
| --- | --- |
| `skills/<名前>/` | スキル。Codex 側の対は `.codex/skills/<名前>/`（[.codex/README.md](../.codex/README.md)） |
| `agents/<名前>.md` | 読み取り専用の役（finder・verifier など）。スキルが並行の作業を任せる先 |

## rtk

rtk はシェルの出力を縮めて文脈を節約する道具で、版は `mise.toml` が pin する（ADR-0501 決定33 の但し書き）。
使ってよい形と、原文で読むものは AGENTS.md の *使うコマンド* が持つ。Codex は rtk を使わない（`.codex/rules/rtk.rules`）。
`Makefile`・`.makefiles/`・`.github/`・`docker/`・`docker-compose.yaml`・`.lefthook.yaml`・`scripts/` の追跡された
ファイル（Markdown と、検査の表そのものを持つ `scripts/versions/agenttools*.go` を除く）に rtk が現れないことは、`make versions-check`（`scripts/versions` の `agent-check`）が
確かめる。

**rtk は所有者が先に入れる。** `mise install` が入れる。入っていない手元でエージェントが `rtk` を打つと、mise の
shim が自動で入れ、`mise.lock` を書き直して `.mise/` を作るので、自動の導入に任せない。

### ホームの hook を入れない

`rtk init -g` は、エージェントが打つコマンドを自動で rtk へ書き換える hook をホームの設定に置く。この
リポジトリで作業するエージェントの手元には入れない（AGENTS.md の *使うコマンド*）。理由は3つある。

- **書き換えが黙って起きる。** 検査の所見・件数・plan を、行を落としうる出力で読んだことに気づけない
- **pin が効かない。** hook は `PATH` の rtk を引くので、`mise.toml` の版と別の版が走りうる
- **チェックアウトに入らない。** hook とその除外の一覧はホームに在り、リポジトリから揃えられない
