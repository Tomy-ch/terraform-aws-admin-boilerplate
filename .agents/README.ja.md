> このファイルは `README.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# `.agents/`

エージェントの道具が読む、エージェントに依らない宣言を置く。Claude Code と Codex のどちらの道具が読んでも同じ中身に
なるよう、どちらかのディレクトリ（`.claude/`・`.codex/`）には置かない。リポジトリの規約は [AGENTS.md](../AGENTS.md)
が持つ。

## 置き場

| パス | 中身 |
| --- | --- |
| `cluster/core.toml` | クラスタのスキルの共通の本文（複数のリポジトリが同じ字面で持つ）の、それぞれの SHA-256 の宣言（照らすのは `make skill-lint`） |
| `doc-pair/doc-pair.toml` | Markdown の正本と訳の対の、免除と未訳の猶予の宣言（読むのは `make doc-pair-lint`） |
| `doc-router/routes.conf` | 編集先のパスから、その変更を統べる文書を引く表 |

## doc-router

編集先のパスから、そのファイルを統べる文書を引く表である。引くのは、最も近い README（上へ辿って導く）と、この表で
当たった行の文書。書式と照らし方の正本は `scripts/lib/docrouter` の package doc にある。

ファイルを書く直前に、Claude Code の Edit・Write と Codex の apply_patch の PreToolUse の hook（`agent-hook doc-router`）が、
編集先ごとに引いた文書をエージェントの文脈へ渡す。編集は止めない。

- **最も近い README は書かない。** 上へ辿れば出てくるものを表に置くと、README を移した日に表だけが古くなる
- **表は不完全でよい。** 載っていないパスは README だけを知らせる。足すのは、最も近い README から辿れない文書で、
  その根拠（ADR の決定など）を確かめられた行だけにする。間違った行が唯一の欠陥である
- **`make doc-router-lint` が見る**のは、各行の glob が追跡されたファイルに当たることと、文書が追跡された通常の
  ファイルとして在ること。文書がそのパスを本当に統べているかは見ない —— そこはレビューに残る
