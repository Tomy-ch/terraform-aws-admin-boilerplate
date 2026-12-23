# `.claude/`

このリポジトリで Claude Code が読む設定を置く。リポジトリの規約は [AGENTS.md](../AGENTS.md) が持ち、ここには
置き場と、Claude で道具を使うときの運用だけを書く。

## 置き場

| パス | 中身 |
| --- | --- |
| `skills/<名前>/` | スキル。Codex 側の対は `.codex/skills/<名前>/`（[.codex/README.md](../.codex/README.md)） |
| `agents/<名前>.md` | 読み取り専用の役（finder・verifier など）。スキルが並行の作業を任せる先 |
| `worktrees/` | 作業用の worktree（gitignore 済み） |

## rtk

rtk はシェルの出力を縮めて文脈を節約する道具で、版は `mise.toml` が pin する（ADR-0501 決定33 の但し書き）。
どの make・workflow・イメージも呼ばない。使ってよい形と、原文で読むものは AGENTS.md の *使うコマンド* が持つ。

### ホームの hook を入れない

`rtk init -g` は、エージェントが打つコマンドを自動で rtk へ書き換える hook をホームの設定に置く。この
リポジトリはそれを入れない。理由は3つある。

- **書き換えが黙って起きる。** 検査の所見・件数・plan を、行を落としうる出力で読んだことに気づけない
- **pin が効かない。** hook は `PATH` の rtk を引くので、`mise.toml` の版と別の版が走りうる
- **チェックアウトに入らない。** hook とその除外の一覧はホームに在り、リポジトリから揃えられない

それでも自分のマシンに入れるなら、出力を値として読むコマンドを除外の一覧に入れる。

| 除外 | 理由 |
| --- | --- |
| `gh` | `--json` の出力で判断する（`mergeable`・`baseRefName`・`state`） |
| `make` | 出力そのものが値の target があり（`base-branch`・`help`）、`make ai-<target>` が出力をすでに退避する |
| `curl` | 応答の本文を確かめる |
| `terraform` | plan の行と件数を読む |
| `aws` | API の JSON を値として読む |
| `conftest`・`opa` | Policy の判定と件数を読む |
