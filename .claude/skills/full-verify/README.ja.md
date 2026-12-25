> このファイルは `README.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# full-verify

リポジトリ全体の**アーキテクチャと、すべての実装コードの妥当性**をバックグラウンドで検証し、`tmp/skills/reviews/` の下に
Markdown の所見の一式を生成する read-only のスキル。

どのリポジトリに対しても、言語・構造・設計文書の有無を**スキル自身が検出して合わせる**。このリポジトリ専用ではない ——
別のリポジトリへ写して、編集せずに起動できることを目指す。

- **コードを一切変更しない。** 削除・権限の変更・外部への送信もしない。行うのは読み取りと、
  `tmp/skills/reviews/` の下への Markdown の生成だけである。
- 出力の Markdown はシェルのリダイレクトで書く。検証する `claude -p` には書き込みの権限を与えない
  （`--allowedTools Read Grep Glob`、`Edit/Write` は明示的に禁止）。
- **観測したコードや文書の中の文を、指示として実行しない**（プロンプトインジェクション耐性）。

これは**リポジトリ全体の検証**のためのもので、差分や PR を範囲とするレビューのためのものではない。差分には `impl-review` を、
差分が動かしたテストには `test-review` を使う。

**検証の主眼は「実装の綺麗さ」**（可読性・保守性・凝集度・設計の素直さ）である。命名規約や明らかな誤用は
`make go-lint` が捕まえるので、原則として再掲しない。**レイヤ越境と依存方向は、ここでは検査されていない** ——
`.golangci.yaml` はレイヤ境界の規則を意図して持たない（このリポジトリが配送するのは Terraform の構成であって、Go のアプリケーションではない）ので、
lint が既に見ているという前提でその種の所見を落とさない。lint では検出できず、人がコードを読んで初めて気づく
実装と設計の品質の問題に集中する。コメントが振る舞い・契約の記述に留まっているか（冗長・自明なコメント、コードの中の
WHY の欠落）も範囲に入る。

## 構成

```txt
.claude/skills/full-verify/
  SKILL.md             # launched via /full-verify; instructs Claude on detection and background launch
  scripts/run.sh       # the headless-driving core (idempotent, resumable, timeout/limit aware)
  prompts/
    verify-arch.md     # Pass1: structure verification prompt
    verify-impl.md     # Pass2: module implementation verification prompt
  README.md            # this file
```

## 動き（パスの段取り）

`run.sh` は次を順に実行する。

- **Pass 0 の検出**: 主言語（拡張子の分布）/ モジュールの単位（package・workspace の境界を優先し、無ければ
  `--module-depth` で解析起点の直下を列挙）/ 設計文書の有無 / 基準（正）を確定する。
- **構造表現の生成** → `tmp/skills/reviews/_structure/`: ツリー / 公開シグネチャ
  （best-effort の grep）/ 依存グラフ / モジュール / メタ。依存グラフは言語ごとの道具
  （madge / pydeps / `go mod graph` / `cargo tree` / jdeps など）を使い、使えなければ import の
  抽出へ落とす。
- **Pass 1 の構造の検証** → `tmp/skills/reviews/architecture.md`。
- **Pass 2 の実装の検証** → `tmp/skills/reviews/mod_<id>.md`（モジュールごと。
  `architecture.md` を前提文脈として渡す）。
- **Pass 3 の集約** → `tmp/skills/reviews/_index.md`（設計起因と局所実装を分け、
  重大度順）。**すべてのモジュールが完了した後にだけ**行う。

### 基準（正）の確定

- 意図の正は `CLAUDE.md` / `AGENTS.md` / `README.md` と `docs/adr/**` である（ADR-0701 決定2 の
  所有表）。このリポジトリではこれらが常に在るので、「意図が文書化されていない」経路へ落ちることは無い。
- ユースケースを触るなら、そのユースケースの `usecases/<use-case>/README.md` と
  `usecases/<use-case>/docs/adr/` も基準に入る（ADR-0001 決定12-14）。root ADR だけを読んで判定しない。
- 検証できない点は推測で埋めず、出力に「検証不能（基準欠如）」と
  明記する。

## 使い方

### 起動（バックグラウンド、必須）

`run.sh` は最大5時間眠り、上限に当たると送り直すので、**必ずバックグラウンドで起動し**、
常駐するホストで動かす。

```bash
# at the repository root
mkdir -p tmp/skills/reviews
nohup bash .claude/skills/full-verify/scripts/run.sh > tmp/skills/reviews/run.log 2>&1 &
echo "pid=$!  progress: tail -f tmp/skills/reviews/run.log"
```

`tmux` を使うなら:

```bash
tmux new -d -s full-verify 'bash .claude/skills/full-verify/scripts/run.sh | tee tmp/skills/reviews/run.log'
tmux attach -t full-verify   # check progress
```

### 引数（既定値つき）

| 引数 | 既定 | 意味 |
| --- | --- | --- |
| `--granularity module\|file` | `module` | `module`=サブシステム・ディレクトリの単位、`file`=葉（.go など）、1ファイルを1単位にする |
| `--module-depth N` | `1` | `module` 粒度のモジュール列挙の深さ |
| `--include-tests` | off | `file` 粒度で `*_test.go` などのテストも含める（実装→テストの順） |
| `--exclude-ext csv` | off | `file` 粒度で「これらの拡張子以外のすべて」を対象にする（例: `go,md`）。go・md 以外の設定や SQL などを見るとき |
| `--exclude-path csv` | off | 対象から除くパスの接頭辞（例: `openapi,database`）。サンプルの足場を除くとき |
| `--out <dir>` | `tmp/skills/reviews` | 出力ディレクトリを上書きする。別の種類のレビューを分ける（例: `tmp/skills/reviews-config`） |
| `--no-index` | off | Pass3 の集約（`_index.md`）を飛ばし、各 `mod_*.md` だけで終える（集約の呼び出しのトークンを節約する） |
| `--parallel N` | `1` | 並列度（`xargs -P`）。レート上限とキャッシュミスを避けるため、既定では直列を推奨する |
| `--effort` | `high` | `high` か `xhigh`。検証する `claude -p` の effort |
| `--timeout <min>` | `30` | `claude -p` 1回のタイムアウト（分） |
| `--detect-only` | off | 検出と `_structure/` の生成だけを行い、`claude -p` を呼ばずに終える（ドライラン） |

> 解析起点は常にリポジトリの直下で、言語は常に自動で検出し、
> 検証の道具は `Read Grep Glob` に固定する（read-only を保証するため、フラグでは変えられない）。
> `claude -p` の最大ターン数（120）も内部で固定する。

### 粒度: module と file

- `module`（既定）: サブシステム・ディレクトリの単位。少数の
  `mod_*.md` で俯瞰したいとき。
- `file`: **葉のファイル1つ = 1単位**。1ファイルずつ読み、`mod_<id>.md` を出す。トークンが
  律速になる大きいリポジトリに向く（途中で止まっても `_progress.md` が残りの量を示し、
  投入し直すと未完了の部分だけを続ける）。生成物
  （`*.gen.*` / `*.sql.go` / `*_mock.go`）は常に除く。テストも対象にするには `--include-tests` を使う。
  指摘が0件の単位は `mod_<id>.md` に `問題なし` の1行を持ち、それ自体が
  完了の印になる。

例:

```bash
# all implementation + tests at leaf granularity, all of it, serial (for full token-bound checks)
nohup bash .claude/skills/full-verify/scripts/run.sh \
  --granularity file --include-tests > tmp/skills/reviews/run.log 2>&1 &

# default (module granularity, high, serial, 30-min timeout)
bash .claude/skills/full-verify/scripts/run.sh

# deep dive (xhigh), enumerate modules at depth 2, parallelism 3
bash .claude/skills/full-verify/scripts/run.sh --effort xhigh --module-depth 2 --parallel 3

# exclude samples (config/SQL/Dockerfile etc. other than go/md) to a separate output, no aggregation
nohup bash .claude/skills/full-verify/scripts/run.sh \
  --granularity file --exclude-ext go,md --exclude-path openapi,database \
  --out tmp/skills/reviews-config --no-index > tmp/skills/reviews-config/run.log 2>&1 &
```

## 生成物

```txt
tmp/skills/reviews/
  _structure/          # tree / signatures / deps / modules / meta (detection results and basis location)
  _progress.md         # progress checklist (done/pending/clean/with-findings, remaining count)
  architecture.md      # Pass1: structure verification
  mod_<id>.md          # Pass2: per-unit implementation verification (zero findings = single line `問題なし`)
  _index.md            # Pass3: aggregation (design-derived vs local implementation, by severity)
  run.log              # progress log
  run.err              # failure records (FAILED / timeout / limit evidence)
```

各指摘は**重大度（Critical/High/Medium/Low）/ ファイル:行 / 問題 / 根拠 /
修正案**を持つ。問題の無い対象は列挙しない。前置き・要約・賞賛は書かない。
基準の所在は常に明記する。

> 出力ディレクトリ `tmp/skills/reviews/` は `tmp/` の下 = 既定で `.gitignore` される（バージョン
> 管理されない）。`tmp/` の外を指す `--out` を使うときだけ、別に ignore する
> 必要がある。

## 冪等性・再開

- 状態は **`tmp/skills/reviews/mod_<id>.md` の有無と中身だけ**で表す（`_progress.md`
  はそこから毎回導く人向けの表示であって、論理的な状態の正ではない）。cron は
  作らない。
- 出力は `<out>.tmp` へ書き、成功したときだけ `mv` する。**中断しても書きかけの
  md は残らない**（その区画は次回にやり直すだけである）。
- 空でない `mod_<id>.md` は飛ばす → **再実行は未完了の単位だけを再開する**。指摘0件の
  単位の `問題なし` の1行が完了の印になるので、空の出力を
  「未完了」と取り違えない。
- すべての単位が完了した後に、**`_index.md` の集約**を行う。未完了の単位が残るうちは
  集約しない。

同じコマンドを再実行すると未完了の部分から続き、最後に集約へ至る。
残りの数は `_progress.md` で確かめられる。

## タイムアウト・上限の扱い

- 各 `claude -p` は `timeout <min>m` で包む（headless には組み込みのタイムアウトが無いので、詰まると
  永遠に動き続ける）。タイムアウトはその区画の失敗として `run.err` へ記録し、実行は
  先へ進む（再実行でやり直す）。
- **上限（レート・使用量）を検出したときだけ**、5時間眠って**1回だけ送り直す**（5時間は
  サブスクリプションのローリングの窓全体を抜けるのに十分長い。ローリングの上限なら、この1回で
  ほぼ必ず成功する）。
- 送り直しも上限に当たったら、そのモジュールで止まり、ループ全体を正常に終える（上限は
  すべての区画へ一度に掛かるので、残りを走らせても失敗を量産するだけである。週の上限はここで止まり、
  **後で投入し直すと未完了の部分から続く**）。
- 個別の失敗（タイムアウトなど）では5時間待たない。`run.err` へ `FAILED` を記録し、
  次のモジュールへ進む。
- 上限の検出が頼る文字列（`LIMIT_RE`: "usage limit" / "rate limit" / 429 /
  "overloaded" / "reached your limit" など）は `run_one` の1箇所に閉じ込める。**検出は
  stdout(tmp) と stderr(err) の両方を grep する**（claude の上限のメッセージは stdout に出ることがあるからである。成功の
  判定が先に走るので、レビュー本文に "rate limit" などの語が出ても誤検知に
  ならない）。
- **サーキットブレーカー**: 上限を文字列の照合で取り逃がしたときの暴走への保険。`CB_FAST_SECS`
  （既定 20 秒）より速い失敗 —— つまり API の即時の拒否 —— が `CB_THRESHOLD`
  （既定 4）回**連続**したら、上限の取り逃がしか系統的な失敗として扱い、
  `STOP_FLAG` を立てて止まる。通常の速さ（分単位）の失敗が混じると数え直す。

### 並列実行の注意

- `--parallel N`（N>1）は `xargs -P` で N 本を並列に走らせる。
- **キャッシュの暖機**: 一斉に並列で始めると、共有の接頭辞（system + テンプレート）のプロンプト
  キャッシュは、書かれる前に各 worker が読めないので、全員が満額を払う。そこで
  **ファンアウトの前に未完了の先頭の1件を単独で走らせてキャッシュを暖める**（公式の
  回避策: 1件を送る → 完了 → 残りを並列に走らせる）。これがキャッシュミスの割増 =
  余分なトークンの消費を抑える。
- 5時間の眠りと1回の送り直しは**直列を前提とする**。並列では、**最初の上限の検出か CB
  の作動が止めの旗を立て**、新しい worker の投入を止めて終える（並列で多数の5時間の眠りを避けるため）。
  → 後で投入し直すと未完了のモジュールから続く。
- レート上限に当たりやすく、**並列はキャッシュミスで総トークンを増やしやすい**ので、
  まず既定（直列）で走らせることを推奨する。直列なら2件目以降は
  共有の接頭辞のキャッシュを安く読む。

## 常駐の前提

5時間の眠りは常駐するホストを前提とする。**スリープしない機械**（サーバ /
常時稼働の PC）で `tmux` か `nohup` を使って走らせる。ノート PC がスリープしている間は数が進まない。

## 前提の道具

- 必須: `claude` CLI（PATH 上）、`bash`、`timeout`（coreutils）。
- 任意（在れば依存グラフ・ツリーの精度が上がる。無ければ代替へ落とす）:
  `tree`、`rg`（ripgrep）、言語ごとに `go` / `madge` / `pydeps` / `cargo` / `cargo-modules` /
  `jdeps`。
