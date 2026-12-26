> このファイルは `README.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# .makefiles

## 役割

`make` のターゲットの定義。リポジトリ直下の `Makefile` が、ここの `.mk` を `include` して組み上げる。

make が持つのは、運用機構（`scripts/`）と道具を呼び出す**順序**と、軽い条件分岐だけである。判定・計算・
繰り返しと処理のスクリプトは運用機構の Go が持ち、テストも Go が持つ
（[0702](../docs/adr/0702-repository-operations-substrate.md) 決定24・25）。
各ツールが何を検査するかは [`scripts/README.md`](../scripts/README.md) が持つ。ここはその起動だけを持つ。

**ターゲットの一覧は手で書かない。** 一覧の正本は、`Makefile` と、そこから `include` で辿るファイルの
`.PHONY: <名前> ## <説明>` の宣言である。領域ごとの節の表は、`make makefiles-readme-apply` がその宣言から書く
生成区間で、`make help` も同じ宣言から一覧を出す（[0701](../docs/adr/0701-documentation-ownership-and-language.md) 決定2・4）。
区間の中を手で直さず、宣言を直して生成し直す。区間と宣言のずれは `make makefiles-readme-check` が落とす。
表の外の散文が持つのは、宣言から読めないことだけである。

## 命名規約

規約（検査は持たず、`.mk` を足す Pull Request のレビューが見る）:

- **レシピは道具を順に呼ぶことと、軽い条件分岐だけを持つ。** 処理のスクリプトとテストを `.mk` に
  書かない。処理を持った時点で、その機構を丸ごと運用機構の Go へ置き換える（0702 決定25）。
- **canary も make のターゲットにしない。** 検査が落ちるべき入力で落ちることは、検査の Go が本走査の前に同じ起動の中で
  確かめる（0702 決定25）。
- **`.mk` を足したら、同じ変更で `Makefile` か、それを使う `.mk` に `include` を足す。** どこからも
  `include` されない `.mk` は何も定義しない。
- 一覧に出すターゲットは `.PHONY: <名前> ## <説明>` の1行で宣言する。この形でない行は `make help` にも
  領域ごとの節の表にも出ない（下の「補足」）。
- **ターゲットを足したら、同じ変更で `make makefiles-readme-apply` と `make agent-rules-apply` を走らせる。**
  `.makefiles/` に新しいディレクトリを足したら、正本 `README.md` と本書の両方の領域ごとの節に `###` の節と生成区間の印を
  置く。apply は区間の中だけを書き、節と印を足さず、どちらかに区間が欠けていれば、どちらのファイルも書かない。
- 宣言を各所へ書き込むターゲットと、そのずれを落とすターゲットは `-apply` と `-check` の対にする
  （0702 決定10・11）。
- **`ai-` で始まる名前はターゲットに付けない。** `make ai-<target>` の入口に予約している（下の「補足」）。
  `scripts/agent/agent-rules` が、その名前の宣言と規則を誤りとする

## 補足

### 一覧に出る条件

`make help` と領域ごとの節の表は、`Makefile` から `include` を辿ったファイルの、`.PHONY: <名前> ## <説明>`
という形の行だけを集める。読み方は `scripts/lib/makedecl` が持ち、`scripts/lint/makefiles-readme`（表と `help`）と
`scripts/agent/agent-rules` が同じ読み方を使う。

- `## <説明>` を持たない `.PHONY` はターゲットとして機能するが、一覧には出ない（`help` 自身がそう）
- `.PHONY` の**直下に続く** `##` のブロックは読まない。あれは読み手のための散文である
- `##` を持つのに形の違う `.PHONY` の行、同じ名前の2度目の宣言、`include` されていない `.mk` は、
  一覧から黙って外さず、`make help` と apply・check を誤りで止める

だから「このターゲットは在るか」の答えは `.mk` を探すことではなく、`make help` を叩くか、領域ごとの節の表を
読むことである。表は節ごとに、宣言したファイルの `.makefiles/` からのディレクトリで分ける（リポジトリ直下の
`Makefile` と `.makefiles/` 直下のファイルは「直下」の節）。

### 検査の起動

検査の定義は1箇所に置き、実行環境の差は起動の前置きだけで表す（[0503](../docs/adr/0503-tool-execution-form.md) 決定8-9）。
前置きは `runner.mk` が組み立て、`RUNNER_MODE`（既定 `container`、CI は `host`）で切り替わる。

| 形 | 何を起動するか | 使う場面 |
| --- | --- | --- |
| `$(GO_TOOL)` | Go 側のツールランナー | `mise.toml` が pin した Go 製の既製品（golangci-lint、trivy、hadolint ほか） |
| `$(NODE_TOOL)` | npm 側のツールランナー。host では `docker/tools/node` の lockfile を frozen で入れてから、入れた先の道具を起動する（`scripts/toolchain/node-tools` の `exec`） | markdownlint-cli2、commitlint |
| `$(PY_TOOL)` | PyPI 側のツールランナー。host では `python/pylock.graphify.toml` を宣言と lockfile の組を照合し、ハッシュ照合つきで venv へ同期してから、venv の道具を起動する（`scripts/toolchain/python-tools` の `exec`） | graphify |
| `$(call RUN_SCRIPT,<名前>,<引数>)` | `scripts/<名前>` をビルドして起動 | このリポジトリが書いた検査 |
| `$(call RUN_SCRIPT_HOST,<名前>,<引数>)` | 同上、ただしコンテナを経由しない | ADR-0503 決定4 のホストの行（実環境の資格情報で `aws` を起動するもの、ツールランナーの提供段に無い前提を要するもの、lockfile の生成と照合）に当たるもの。入口ごとの区分は、入口の宣言の直上の印 `# host(<区分>/<道具>): <区分> — <理由>` が持つ（語彙と照らし方は `scripts/workflow/host-entry-lint`、`make host-entry-lint`）。例: イメージの mise 本体の写しを書き直す（コンテナの経路は起動の前にイメージを組み、写しの mise が mise.toml の下限に満たないとそこで落ちる）、`docker` を呼ぶ（上流がイメージとして配布する道具 —— Checkov / KICS / Semgrep CE —— は `scripts/terraform/iac-scan` が mount せずに起動する。ADR-0503 決定4・7）、イメージの build の入力（写し）を直す・照らす（そのイメージを組めることを前提にしない）、子の make を起動する（子の make が検査ごとに前置きを選び、ホストの terraform や docker を起動する。`scripts/release/check-set`）、GitHub の API を引く（`RUN_SCRIPT_HOST_GITHUB` で、token を build に渡さず起動した道具にだけ渡す）、一覧を読むだけの入口（`make help`。`Makefile` の既定の goal なので、引数の無い `make` も同じ） |
| 前置きなし（`terraform` を直接） | ホストの terraform | Terraform 側の検査（ADR-0503 決定4・5）。TFLint だけは `$(GO_TOOL)` を経由する |

最後の1つが要る理由は呼び出し側ごとに違い、いずれも「ツールランナーが提供できない前提」に帰着する
—— 提供段に version manager を残さない形でイメージを組んでいる（[0503](../docs/adr/0503-tool-execution-form.md) 決定11）、
イメージの mise 本体が下限に満たないとツールランナーを組めない、ツールランナーに `docker` が入っていない、子の make がホストの道具を起動する、`git` / `gh` / GitHub の API がホストの資格情報を使う、一覧を読むだけの入口に docker を要らせない。**どれに当たるかは
呼び出し元の `.mk` のコメントが持つ。**

**この表は検査の起動を尽くす。操作系はここに入らない** —— 領域ごとの節の `github/operation/` と
`terraform/operation/` を見よ。

`RUN_SCRIPT` がビルドしてから起動するのは、`scripts/` がモジュールルートで `go -C scripts run` が
作業ディレクトリをそこへ移す一方、各ツールはリポジトリ直下を基準にパスを解決するためである。

### エージェントの静かな入口

`make ai-<target>` は `<target>` を子の make で走らせ、標準出力と標準エラーをまとめて `tmp/ai-logs/<target>.txt` へ
上書きで書く（入口は `agents/quiet.mk`、判定とログと終了コードの扱いは `scripts/agent/ai-quiet`）。成功のときは何も
出さずに 0 で終わる。失敗のときは、ログの場所と子の make の終了コードを1行出し、同じ終了コードで終わる。外側の
make が出す `make: *** [ai-<target>] Error N` はそのまま残る。

- **文面は加工しない。** 色の制御文字も件数の行もログに残る。成否は子の make の終了コードだけで決める
- **成功のときもログを残す。** 何も出ないことは所見が無いことの証拠ではないので、検査の所見や件数を報告する
  ときはログの全文を読む
- **接頭辞にしたのは、接尾辞の `%-ai` だと既存のパターン規則と一致先が割れ、負けた側が黙って別のことをするため**。
  接頭辞は `agents/quiet.mk` の `override AI_QUIET_PREFIX` の1か所に置き、`scripts/agent/agent-rules` と `scripts/lint/skill-lint` も
  そこから読む（override なのは、コマンドラインで置き換えると入口の綴りが Codex の rules から外れるため）
- **出力そのものを読むターゲットは包まない** —— 出力が値か成果物であるものと、報告だけで 0 を返すもの。その
  ターゲットの `.mk` から `override AI_QUIET_EXCLUDE += <make の filter のパターン>` で足し（override なのは
  コマンドラインの代入で一覧が消えないため。ほかの書き方は `scripts/lint/skill-lint` が落とす）、`ai-` を付けて呼ぶと素の呼び方を示して失敗する。いまの一覧は
  `rg -n AI_QUIET_EXCLUDE Makefile .makefiles` で引く
- 静かに走らせられない名前（`/`・`=`・空白を含む、`ai-` を重ねるなど）は、子を起動せずに失敗する
- **同じ worktree で同じターゲットを同時に走らせると、後から来た方が「実行中」で落ちる**（ターゲットごとの
  ロック。置き場は `tmp/ai-locks` で、`clean-ai-logs` は消さない）。**`ai-` を `-j` で複数並べない** —— ターゲットごとに別の子の make が起動するので、共有する前提
  （`tf-init` など）が子ごとに重ねて走る。複数を走らせるなら素の make で並べる
- `make -n`・`-q`・`-t` で呼ぶと、ログへ回さずに子の出力をそのまま出す（入口の道具のビルドは走る）
- ログが symlink なら辿らずに落ちる。子がシグナルで終わったときは、128 にシグナルの番号を足した終了コードで
  失敗の1行を出す
- 子の標準入力は空なので、入力を求めるターゲットはプロンプトを出したまま止まらずに落ちる
- CI と `.lefthook.yaml` は素のターゲットを呼ぶ。そうでなくなったことを見つける検査は無い
- Codex の rules は、禁止するターゲットの `ai-` の綴りも禁止する（`scripts/agent/agent-rules`）

### ローカルのフックとの関係

`.lefthook.yaml` は `make <target>` を呼ぶだけで、検査を定義しない。権威は CI にあり、フックは
速いフィードバックのために在る（[0501](../docs/adr/0501-development-tooling-composition.md) 決定26）。
**フックでのみ成立する検査を作らない**（[0702](../docs/adr/0702-repository-operations-substrate.md) 決定19）。

pre-commit の重い検査は、`hygiene/load-band.mk` の `gate-<名前>` 越しに呼ぶ。ホストが飽和していて、commit する変更で PR の
CI がその検査を走らせるときだけ、手元では走らせず、任せたことを出力する。判定の詳細は `scripts/README.md` の
load-band の行が持つ。CI は `gate-*` を呼ばず、元の入口を呼ぶ。

## 領域ごとの節

### `agents/`

エージェントの作業を支える入口 —— ターゲットを静かに走らせる `ai-<target>`（「補足」）、sync-ai の移植の契約を
Codex へ渡す入口、エージェントに走らせない・確かめてから走らせる操作の Codex の rules と Claude Code の設定の生成と照合、
Claude Code の hook の binary の build。何をどこに置くかは `.codex/README.md` と `.claude/README.md` が、分類と行の表は
`scripts/lib/agentrules` が持つ。

<!-- BEGIN_MAKE_TARGETS agents/ -->

| Target | Description |
| --- | --- |
| `agent-hook-build` | Claude Code と Codex の hook の binary（tmp/bin/agent-hook）を、入力の hash を埋め込んで build |
| `agent-rules-apply` | エージェントに走らせない・確かめてから走らせる操作の Codex の rules（.codex/rules/）と、hook の表を含む Claude Code の設定（.claude/settings.json）と Codex の hook（.codex/hooks.json）を宣言から生成 |
| `agent-rules-check` | .codex/rules/ と .claude/settings.json と .codex/hooks.json が宣言どおりか検証（書き換えなし。無い生成物もずれとする） |
| `clean-ai-logs` | make ai-&lt;target&gt; のログ（tmp/ai-logs）を消す |
| `closed-loop-mark` | 動かしている session の開いた窓に段の時刻を打刻する（NAME=&lt;.agents/closed-loop/config.json の段の名前&gt;。開いた窓が無ければ何もしない） |
| `closed-loop-report` | この clone の窓の、送出の状態と、段の間の秒数と、所見（閉じていない、打刻が前後しているなど）を出す（何も書かない） |
| `closed-loop-send` | 閉じて未送出の窓を、origin の issue tracker へ Feedback Issue として送る（結果は git の共通ディレクトリの下の closed-loop/send.log） |
| `closed-loop-send-dry` | closed-loop-send が送る予定の宛先と label の候補と題と本文を出す（gh を起動せず、何も書かない） |
| `closed-loop-weekly` | origin の feedback の Issue を分類ごとに集計して Markdown の表を出す（Issue を読むだけ。週次の workflow が Job Summary へ写す）。期間は FROM=・TO=（YYYY-MM-DD。JST の完了した日で両端を含む。既定は直近に完了した月曜から日曜） |
| `sync-ai-handoff` | sync-ai の移植の契約を Codex へ非対話で渡し、対象の変更を報告する（CONTRACT=&lt;tmp/skills/sync-ai/ の下の契約&gt; TARGETS="&lt;.codex/skills/&lt;name&gt; か .codex/agents/&lt;file&gt;&gt; ..."、モデルは MODEL=、上限は TIMEOUT=&lt;Go の期間&gt;） |

<!-- END_MAKE_TARGETS agents/ -->

### `docker/`

Dockerfile と compose の検査、image digest の固定。

<!-- BEGIN_MAKE_TARGETS docker/ -->

| Target | Description |
| --- | --- |
| `docker-lint` | Dockerfile を hadolint で検査 |
| `mise-npm-disabled-check` | mise が mise.toml の npm: の道具を入れる対象にしていないか検証 |
| `node-tools-image-check` | node_tools のイメージを組み、pnpm の照合と lockfile の frozen install を実際に通す |
| `node-tools-lock` | docker/tools/node の lockfile を package.json から作り直す |
| `node-tools-lock-check` | docker/tools/node の lockfile が package.json と供給網の窓に合うか検証（書き換えなし・CI用） |
| `pin-images-apply` | lockfile を元に FROM / compose image を digest へ正規化 |
| `pin-images-check` | FROM / compose image が lockfile 通り固定済みか検証（書き換えなし・CI用） |
| `pin-images-resolve` | FROM / compose image の tag を digest へ解決し lockfile を更新 |
| `pin-pnpm-check` | Dockerfile の pnpm の版と照合値が宣言どおりか検証（書き換えなし・CI用） |
| `pin-pnpm-resolve` | mise.toml の pnpm の版と配布物の sha256 を Dockerfile へ書く |

<!-- END_MAKE_TARGETS docker/ -->

### `github/`

workflow と action の検査、commit message、egress の SSOT、action と runner の固定、ベースブランチの解決。commit message の範囲の判定は `scripts/release/commit-range` が持つ。

<!-- BEGIN_MAKE_TARGETS github/ -->

| Target | Description |
| --- | --- |
| `actionlint` | workflow の構文と run: のシェルを検査 |
| `actions-cutoff-lint` | 打ち切られた job でも PR に結果が残ることを検査 |
| `actions-lint` | GitHub Actions の定義を検査（actionlint + composite + シェル） |
| `actions-mise-pin-lint` | mise 導入 action の版・digest・キャッシュキーの三点一致を検査 |
| `actions-shellcheck` | composite action の run: を検査 |
| `base-branch` | 最新のリリースラインのブランチ名を1行で出力する（線の形は branches.json） |
| `check-callers-apply` | 検査の宣言（checks.json）から、検査を呼ぶ workflow（手動の検証ほか）の呼び出しの job を印の間へ書く |
| `check-paths-apply` | 検査の宣言のうち paths を導く検査（terraform-gates）の scripts/lib の部分を、道具の import の閉包から導いて書く |
| `check-paths-lint` | 検査の宣言の paths が、道具の外の走査器が読む入力を覆い、空の paths が常に走らせる理由を持ち、導く検査の paths が導いたものと一致することを検査（ADR-0603 決定17） |
| `check-triggers-apply` | 検査の宣言（checks.json）と分岐の宣言（branches.json）から、各検査の workflow の起動条件・題・concurrency を印の間へ書く |
| `check-triggers-check` | 各検査の workflow の起動条件・題・concurrency が、宣言から生成したものと一致することを検査 |
| `commitlint` | 直近の commit message を検査 |
| `commitlint-msg` | 標準入力の commit message を検査（lefthook の commit-msg が呼ぶ） |
| `commitlint-push` | push する範囲の commit message を検査（lefthook の pre-push が呼ぶ。commit が0件の範囲は通す） |
| `commitlint-range` | Pull Request がベースの上へ積んだ範囲を検査 |
| `contents-write-lint` | リポジトリへ書き込める token（contents: write）を持つ job の形を検査 |
| `egress-apply` | .github/egress.toml を各 job の先頭の bullfrog の step の三つ組へ反映 |
| `egress-check` | bullfrog の step の三つ組が SSOT と生成の形どおりで、status の関数を持つ step の if: が bullfrog の成功で始まるか検証（書き換えなし・CI/hook用） |
| `go-modules-lint` | Go のモジュールの取得が go-modules の action を通り、復元した cache を go.sum と突き合わせることを検査 |
| `job-tools-lint` | job の make の入口が起動する道具を、その job の前の step が供給しているかを検査（.github/job-tools.json） |
| `notify-channel-lint` | notify.yaml を呼ぶ job が、宣言した系統の secret を渡しているか検査 |
| `oidc-job-lint` | OIDC で role を assume する job の environment・役割・起動条件を検査 |
| `pin-actions-apply` | lockfile を元に uses: を SHA へ固定 |
| `pin-actions-check` | uses: が lockfile 通り固定済みか検証（書き換えなし・CI/hook用） |
| `pin-actions-resolve` | uses: の tag を SHA へ解決し lockfile を更新 |
| `pin-runners-apply` | .github/runners-pin.toml を各 workflow の runs-on へ反映 |
| `pin-runners-check` | runs-on が宣言通り固定済みか検証（書き換えなし・CI用） |
| `policy-rego-check` | CI の Rego のテストの job が terraform を走らせない形か（届くコードと workflow）を検査 |
| `pr-comment-fence-lint` | PR コメント本文が Markdown を壊さないことを検査 |
| `pr-comment-secret-lint` | PR へコメントする job に GITHUB_TOKEN 以外の secret を渡していないか検査 |
| `push-hook-lint` | 手元の pre-push が、push の後では遅い検査を push の差分によらず毎回起動する形であることを検査（ADR-0501 決定26） |
| `release-checks-lint` | usecase ごとの必須の検査の宣言（release-checks.json）を、usecase・検査・Policy の package・env の呼び出しと突き合わせる |
| `required-check-lint` | 保護設定が required とした context の報告 job と起動条件を検査 |
| `runner-token-lint` | GitHub の token が運用機構のビルドとコンテナの環境に渡らず、起動した道具と build の secret にだけ渡ることを検査（ADR-0503 決定4・12） |
| `setup-workflows-enable` | disabled_fork 状態のワークフローを一括で有効化します |
| `shell-brace-lint` | make のレシピ・*.sh・workflow の run で、波括弧の無い変数の直後に全角の文字が来る形を検査 |
| `shell-lint` | ファイルとして置かれたシェルスクリプトを検査 |
| `sonar-findings` | 取得した SonarCloud の所見の頁（SONAR_PAGES）を要約に変え、BLOCKER か HIGH があれば落とす |
| `tf-job-lint` | credentials を持たずに terraform を走らせる job の権限・checkout・uses: を検査 |

<!-- END_MAKE_TARGETS github/ -->

### `github/operation/`

リリースブランチ・リリースタグ・リポジトリ初期化と、apply の失敗を戻す revert のブランチの操作と、Pull Request の plan の件数の読み出し（`pr-plan`。判定は `scripts/release/pr-plan` が持つ）。
取り消しの効かない操作をホストの資格情報で行うので、`RELEASE_TOOL` / `REPO_SETUP` は `RUN_SCRIPT_HOST` で
起動し、`RUNNER_MODE` を経由しない。理由は各 `.mk` のコメントが持つ。

<!-- BEGIN_MAKE_TARGETS github/operation/ -->

| Target | Description |
| --- | --- |
| `apply-revert` | CI が push できなかった revert のブランチを、手元の資格情報で push する（通知のコマンドをそのまま実行する） |
| `branch-major` | releaseブランチ(vX+1.0.0)を作成して、デフォルトブランチに設定(現在のタグ基準) |
| `branch-minor` | releaseブランチ(vX.Y+1.0)を作成して、デフォルトブランチに設定(現在のタグ基準) |
| `branch-patch` | releaseブランチ(vX.Y.Z+1)を作成して、デフォルトブランチに設定(現在のタグ基準) |
| `ci-revert-plan` | [CI] apply の失敗を戻す revert のブランチを用意するかと、その範囲を決める |
| `ci-revert-push` | [CI] ci-revert-plan が決めた範囲を revert し、GH_TOKEN で push する |
| `hotfix-patch` | hotfixブランチ(vX.Y.Z+1)を作成して、デフォルトブランチに設定(現在のタグ基準) |
| `pr-plan` | Pull Request（PR=）の plan の検査（CHECK=）の job のログから、変わる resource と件数の行を出す（読み取りのみ） |
| `sample-remove-check` | 取り除く区分の印と manifest を検査（書き換えなし・CI 用） |
| `sample-remove-paths-apply` | 取り除いた後の木で線の検証の検査を走らせる検査（removed-tree-verify）の paths を、manifest と印から導いて checks.json へ書く |
| `setup-remove-all` | 残っている区分（サンプルと費用の掛かる道具）をすべて取り除き、取り除く道具も消して、生成物を作り直す。DRY_RUN=1 で計画だけを表示 |
| `setup-remove-licensed` | private で費用が掛かる道具を取り除き、生成物を作り直す。ONLY=sonarcloud か ONLY=github-code-security で絞る。DRY_RUN=1 で計画だけを表示 |
| `setup-remove-samples` | サンプルを取り除き、生成物を作り直す。DRY_RUN=1 で計画だけを表示 |
| `setup-repo` | リポジトリの初期化 |
| `tag-line-resume` | 公開したタグの次の線の欠けた段を足す (VERSION=vX.Y.Z NEXT=patch\|minor\|major。タグは打ち直さない) |
| `tag-major` | 必須の検査の記録が達成ならリリースタグ(vX+1.0.0)を作成し、次の線を切る (NEXT=patch\|minor\|major\|none) |
| `tag-minor` | 必須の検査の記録が達成ならリリースタグ(vX.Y+1.0)を作成し、次の線を切る (NEXT=patch\|minor\|major\|none) |
| `tag-patch` | 必須の検査の記録が達成ならリリースタグ(vX.Y.Z+1)を作成し、次の線を切る (NEXT=patch\|minor\|major\|none) |
| `tag-resume` | 打ったタグの Release と記録の asset の欠けを足す (VERSION=vX.Y.Z。タグは打ち直さない) |
| `tag-version` | 必須の検査の記録が達成なら指定の版でリリースタグを作成し、次の線を切る (VERSION=vX.Y.Z NEXT=patch\|minor\|major\|none。タグが無い初回はこちら) |

<!-- END_MAKE_TARGETS github/operation/ -->

### `github/setting/`

ブランチ保護・ラベル・リポジトリ設定の適用と、Pull Request の gate と線の検証の判定の入口（`ci-changes`・`ci-gate-poll`・
`ci-line-poll`）と、needs のすべての成功の判定の入口（`ci-needs-judge`）。
保護設定の判定と GitHub への書き込みは `scripts/repo/repo-settings` が、gate と線の検証と needs の判定は `scripts/release/ci-gate` が持つ。

<!-- BEGIN_MAKE_TARGETS github/setting/ -->

| Target | Description |
| --- | --- |
| `ci-changes` | [CI] Pull Request の gate で走るべき検査を決め、GITHUB_OUTPUT の run へ書く（ADR-0603 決定17） |
| `ci-gate-poll` | [CI] Pull Request の gate の判定を、走るべき検査の workflow の run の問い合わせで行う（ADR-0603 決定17・18） |
| `ci-line-poll` | [CI] 線への push の検証の判定を、木の検査の workflow の push の run の問い合わせで行う（ADR-0603 決定37・38） |
| `ci-needs-judge` | [CI] needs のすべての job が success であることの判定 |
| `deploy-branch-exists` | DEPLOY_ENV のデプロイブランチが在ることを確かめる（読み取りのみ。bootstrap の段4 の apply の前） |
| `deploy-source-check` | [CI] デプロイブランチへ入る Pull Request の head を検査する（ADR-0603 決定31） |
| `promotion-compat-check` | [CI] 線の Pull Request の merge の木を、各デプロイブランチの先頭の昇格の受付が読めるかを確かめる（ADR-0603 決定50） |
| `promotion-egress-gate` | [CI] 昇格を、宛先の env の root が要る egress の宛先を head の job の許可が通すときだけ受け付ける判定 |
| `promotion-lock-gate` | [CI] admin への昇格を1件ずつ受け付ける判定（ADR-0603 決定40〜42） |
| `promotion-lock-merge-check` | admin への merge の直前に、受付の組が今も成り立つかを照らす（PR=・HEAD=） |
| `promotion-order-check` | prd への merge の前に、先行の apply の成功を今の応答で照らす（PR=・HEAD=） |
| `promotion-order-gate` | [CI] prd への昇格を、先行（develop か staging）の apply の成功で受け付ける判定 |
| `promotion-reporter-check` | 昇格の merge の後に、required の名前の check の報告元の workflow を、merge の前の宛先の先頭の木の期待で照らす（PR=・HEAD=。先に git fetch） |
| `promotion-source-check` | 昇格の merge の前に、出所の検査と線の検証の run の成功を今の応答で照らし、head を固定した merge のコマンドを出す（PR=・HEAD=。先に git fetch） |
| `repo-settings-apply` | branches.json と checks.json から ruleset の宣言（rulesets/）の生成する区間と workflow の起動条件（apply の workflow と印 branch-set の行）を生成 |
| `repo-settings-check` | 保護設定の宣言が整合しているか検証（書き換えなし・CI用） |
| `repo-settings-drift` | 保護設定の宣言と GitHub の実態を突き合わせる（読み取りのみ） |
| `setup-branch-protection-apply` | ruleset の宣言（rulesets/）を対象リポジトリの ruleset へ適用（宣言に無い ruleset は消さない） |
| `setup-deploy-branch-create` | DEPLOY_ENV のデプロイブランチを、デフォルトブランチの先頭から作る（管理者が bootstrap で1回） |
| `setup-environments-apply` | environments.json を対象リポジトリの environment へ適用 |
| `setup-gh-login` | ghコマンドでログインを行います |
| `setup-labels-create` | .github/settings/labels.json に基づいてラベルを作成 |
| `setup-labels-delete-all` | すべてのラベルを削除（既存ラベル含む） |
| `setup-ruleset-delete-undeclared` | 宣言に無い名前の ruleset（RULESET=）を、名前に当たるものがちょうど1件のときだけ消す（管理者の資格情報） |
| `setup-vulnerability-reporting-apply` | private-vulnerability-reporting.json を対象リポジトリの Private Vulnerability Reporting へ適用 |

<!-- END_MAKE_TARGETS github/setting/ -->

### `go/`

運用機構（`scripts/`）の Go の整形・Lint・テスト。整形の検査の判定と canary は `scripts/lint/gofmt-gate` が持つ。

<!-- BEGIN_MAKE_TARGETS go/ -->

| Target | Description |
| --- | --- |
| `cover-gate` | 総カバレッジが下限以上かを検査 |
| `go-fmt` | Go を整形 |
| `go-fmt-check` | 整形済みであることを検査 |
| `go-fuzz` | 運用機構の読み手の fuzz の対象を、それぞれ GO_FUZZ_TIME（既定 60s）ずつ走らせる（週次の go-fuzz-schedule.yaml） |
| `go-lint` | Go を golangci-lint で検査 |
| `go-test` | 運用機構のテストを実行 |
| `go-test-cover` | カバレッジ付きでテストを実行 |
| `go-test-fails` | go test のログから失敗だけを抜き出す（LOG= でログ指定、LOG=- で標準入力） |
| `go-tidy-check` | go.mod / go.sum が整っていることを検査 |
| `test-mapping` | 関数・メソッドとテストが 1:1 で対応していることを検査 |

<!-- END_MAKE_TARGETS go/ -->

### `hygiene/`

綴りと `.editorconfig` の一致、editorconfig-checker の無効化の印の形、commit への実行形式の混入。判定と canary は `scripts/lint/typos-gate`・`scripts/lint/editorconfig-gate`・`scripts/lint/editorconfig-directive-lint`・`scripts/release/commit-range` が持つ。

<!-- BEGIN_MAKE_TARGETS hygiene/ -->

| Target | Description |
| --- | --- |
| `binary-blob-lint` | Pull Request が積んだ commit の範囲に、実行形式（ELF・Mach-O・PE）の blob が無いことを検査 |
| `editorconfig-check` | ファイルが .editorconfig の宣言に一致することを検査 |
| `editorconfig-directive-lint` | editorconfig-checker の無効化の印が、理由つきの閉じた範囲だけであることを検査 |
| `gate-go-test` | 負荷が飽和していなければ go-test を走らせ、飽和していれば、この commit で CI が走らせるときだけ任せる |
| `gate-infra-code-gate` | 負荷が飽和していなければ infra-code-gate を走らせ、飽和していれば、この commit で CI が走らせるときだけ任せる |
| `gate-layer-check` | 負荷が飽和していなければ layer-check を走らせ、飽和していれば、この commit で CI が走らせるときだけ任せる |
| `gate-resource-order-check` | 負荷が飽和していなければ resource-order-check を走らせ、飽和していれば、この commit で CI が走らせるときだけ任せる |
| `gate-root-check` | 負荷が飽和していなければ root-check を走らせ、飽和していれば、この commit で CI が走らせるときだけ任せる |
| `gate-tf-lint` | 負荷が飽和していなければ tf-lint を走らせ、飽和していれば、この commit で CI が走らせるときだけ任せる |
| `gate-tf-validate-test` | 負荷が飽和していなければ tf-validate・tf-test・tf-policy・check-plan-expected を走らせ、飽和していれば、この commit で CI が走らせるときだけ任せる |
| `host-entry-lint` | ホストで起動する入口が決定4 の区分の印を持ち、道具がその区分の前提を使うコードを持つかを検査 |
| `load-status` | ホストの負荷の帯と、帯を決めた根拠を出す |
| `typos` | 綴りの誤りが無いことを検査 |

<!-- END_MAKE_TARGETS hygiene/ -->

### `markdown/`

Markdown の体裁、ADR の構造、スキルの参照の実在、この文書の生成区間（判定は `scripts/lint/makefiles-readme` が持つ）。

<!-- BEGIN_MAKE_TARGETS markdown/ -->

| Target | Description |
| --- | --- |
| `adr-lint` | ADR の構造と、外から ADR を指すリンクを検査 |
| `doc-pair-lint` | Markdown の文書が英語の正本と日本語の訳（X.ja.md）の対として揃い、構造が一致するかを検査 |
| `doc-router-lint` | 編集先を統べる文書を引く表（.agents/doc-router/routes.conf）の行が壊れていないかを検査 |
| `makefiles-readme-apply` | .makefiles/README.md のターゲットの表を make target の宣言から生成 |
| `makefiles-readme-check` | .makefiles/README.md のターゲットの表が make target の宣言どおりか検証（書き換えなし） |
| `md-fix` | Markdown の体裁を自動修正 |
| `md-lint` | Markdown の体裁を検査 |
| `plan-ref-lint` | 計画文書の外の追跡ファイルが、v1.0.0 で消す計画文書を参照しないかを検査 |
| `ref-record-lint` | ユースケースと一般 module の README が公式実装の参照記録を持つかを検査 |
| `skill-lint` | スキルと役が名指しした make target と、スキルが名指ししたスキル / パスの実在を検査 |

<!-- END_MAKE_TARGETS markdown/ -->

### `python/`

PyPI 側の道具の lockfile の生成と照合、知識グラフ（[0503](../docs/adr/0503-tool-execution-form.md) 決定14-18）。`graphify-update`・`graphify-query`・`graphify-fetch`・`graphify-source-branch`・`graphify-publish` は必須の検査の経路に載せない。

公開ブランチ（`branches.json` の release_base のデプロイブランチと各線）の知識グラフは、`graphify.yaml` が push のたびに
artifact として公開する（保持は90日）。`make graphify-fetch` を作業の worktree で走らせると、`GRAPHIFY_BRANCH` が在ればそれを、
無ければ作業ブランチ → 同じリポジトリの open な Pull Request の base の連鎖 → PR が無い段の `origin` の追跡先の順に公開ブランチを
探し、成功した実行のうち artifact が残る最も新しいものの共有グラフを `tmp/graphify/shared/<artifact の ID>/` へ取得し、飛ばした実行を出す。detached HEAD・複数の PR・循環・
公開ブランチに届かないときは推測せず、`GRAPHIFY_BRANCH=<公開ブランチ>` の指定を求める。こうして決まるブランチの名前だけを出すのが
`make graphify-source-branch` である。出力の「取得元」のブランチを作業のベース（Pull Request の base）と照らし、「生成元の commit」と
手元の `HEAD` の関係を「鮮度」の行（`一致`・`古い`・`先行`・`分岐`・`不明`）で読んでから、出力が示す
`make graphify-query GRAPH=<取得した graph.json> Q='問い'` で問う。取得は利用者の `gh` の認証を使う。fine-grained の
token では Actions の読み取りの権限が要る。

<!-- BEGIN_MAKE_TARGETS python/ -->

| Target | Description |
| --- | --- |
| `graphify-fetch` | 作業のベースの公開ブランチの共有グラフを取得し、取得元のブランチ・生成元の commit・手元の HEAD との関係（一致・古い・先行・分岐・不明）を出す（GRAPHIFY_BRANCH で明示。照合の手順は /graphify） |
| `graphify-publish` | 知識グラフと生成元の情報（provenance.json）を tmp/graphify/publish/ へ書く（公開の workflow 用。公開ブランチの ref 以外では落とす） |
| `graphify-query` | 知識グラフへ問う（Q='問い'。既定は make graphify-update の出力、GRAPH=&lt;graph.json&gt; で make graphify-fetch の取得分。LLM を呼ばない） |
| `graphify-source-branch` | make graphify-fetch が取得元にする公開ブランチの名前だけを出す（GRAPHIFY_BRANCH で明示） |
| `graphify-update` | 手元の木から Terraform の構成の知識グラフを tmp/graphify/ へ作る（LLM を呼ばない。必須の検査ではない） |
| `py-lock` | python/ の宣言から lockfile を作り直す（PyPI を引くので手元で走らせる） |
| `py-lock-check` | python/ の lockfile が wheel だけ・ハッシュつき・宣言どおり・供給網の窓の外か検証（書き換えなし・CI用） |
| `python-tools-image-check` | python_tools のイメージを組み、lockfile のハッシュ照合つきの同期を実際に通す |

<!-- END_MAKE_TARGETS python/ -->

### `security/`

secret scan、脆弱性・設定の走査、供給網のクールダウン。

<!-- BEGIN_MAKE_TARGETS security/ -->

| Target | Description |
| --- | --- |
| `checkov` | Terraform の誤設定を Checkov で検査（所見があれば落ちる） |
| `go-cooldown-audit` | go.mod 全件の cooldown 状況を棚卸し(警告のみ・ゲートしない) |
| `go-cooldown-gate` | go.mod の差分で追加/更新した direct モジュールが cooldown を満たすか検査(違反でfail) |
| `govulncheck` | 運用機構（scripts/）の Go の依存のうち、呼び出し経路が届く既知脆弱性を検査（報告のみ） |
| `kics` | Terraform の誤設定を KICS で検査（所見があれば落ちる） |
| `push-refs` | push する commit が、secret-scan の範囲（HEAD まで）か公開済みかを検査（標準入力は git が pre-push へ渡す ref の一覧） |
| `secret-scan` | push 予定の commit 範囲に秘密が無いことを検査 |
| `secret-scan-history` | 全履歴を走査（検出ルールの更新で過去が対象になるため定期実行する） |
| `secret-scan-line` | HEAD から届く履歴を走査（線への push。ADR-0302 決定6） |
| `secret-suppression-lint` | 秘密の走査の抑止が、理由つきの fingerprint・path 単位であることを検査 |
| `secret-suppression-lint-line` | secret-suppression-lint を、fingerprint の commit を HEAD から届く履歴と照らして検査 |
| `semgrep` | Terraform の誤設定を Semgrep CE で検査（所見があれば落ちる） |
| `tool-cooldown-audit` | 宣言全件の cooldown 状況を棚卸し（警告のみ・ゲートしない） |
| `tool-cooldown-candidate` | 宣言を書き換える前に、TOOL（mise.toml の鍵）の候補の版 VERSION が cooldown を満たすか検査（違反で fail） |
| `tool-cooldown-check` | 宣言を読めるかだけを検査（上流に問い合わせない） |
| `tool-cooldown-gate` | 宣言の差分で追加/更新したツールと provider が cooldown を満たすか検査（違反で fail。バイパスの違反は、この差分が足したか変えたものだけ） |
| `tool-cooldown-outdated` | 上流の新版を調べ、窓を満たす更新先を報告（窓ではゲートしない。上流を確認できなければ失敗） |
| `trivy-config` | Terraform と Dockerfile の誤設定を検査（閾値は TRIVY_CONFIG_SEVERITY） |
| `trivy-fs` | 依存の既知脆弱性を検査（報告のみ。ブロック判定は trivy-fs-release が持つ） |
| `trivy-fs-release` | 修正版のない脆弱性も含めて依存を検査（リリース昇格ゲート） |
| `trivy-image` | 組んだイメージの OS のパッケージと道具の既知脆弱性を検査（報告のみ。IMAGE= で対象を渡す） |
| `trivy-license` | 依存のライセンスを列挙（報告のみ） |
| `trivy-secret` | 作業ツリーの秘密を検査（gitleaks との重複は意図的） |
| `trufflehog-history` | 全履歴を trufflehog で走査 |
| `trufflehog-line` | HEAD から届く履歴を trufflehog で走査（線への push。ADR-0302 決定6） |
| `trufflehog-scan` | push 予定の commit 範囲を trufflehog で走査 |
| `trufflehog-worktree` | commit 前の作業ツリーを trufflehog で走査 |
| `zizmor` | workflow の template injection を high でゲート |
| `zizmor-audit` | 助言まで含めた全所見を表示（ゲートしない） |
| `zizmor-sarif` | 全所見を SARIF で標準出力へ書き出す（code scanning 連携用） |

<!-- END_MAKE_TARGETS security/ -->

### `terraform/`

Terraform 側の検査（fmt / validate / TFLint / `terraform test` / Policy Test、インフラ内コードの検出、
bootstrap の plan の期待値と identity root の一致）と、その検査自体の検査。Policy Test の opa と conftest は
`$(GO_TOOL)` を経由する。

<!-- BEGIN_MAKE_TARGETS terraform/ -->

| Target | Description |
| --- | --- |
| `check-plan-expected` | bootstrap の plan の期待値が identity root の mock の plan と一致するかを検査 |
| `contact-points` | Terraform のソースから接触点の候補（provider・state の置き場・共有の parameter ほか）を TSV で出す（0件なら失敗） |
| `iac-scan` | Security の4つの道具（Checkov・KICS・Semgrep・Trivy の config）をまとめて走らせる |
| `identity-wildcard-allows-apply` | 宣言 deployment_identity_wildcard_allows から ADR-0201 の組の表の区間を書く |
| `identity-wildcard-allows-check` | ADR-0201 の根拠の表と宣言の組の対応と、組の表の区間が宣言からの生成と一致するかを検証（書き換えなし） |
| `identity-wildcard-allows-propose` | 直前の tf-policy の identity root の plan と宣言の差と、直す途中の行の組の案を出す（書き換えなし） |
| `infra-code-decl-check` | 許可リストの宣言を ADR・ソースの所在・code owner の宣言・検査の宣言（checks.json）と突き合わせる |
| `infra-code-detect` | Terraform の構成からインフラ内コードを検出し、読んだファイルと block を独立の経路と突き合わせる |
| `infra-code-gate` | インフラ内コードを検出し、許可リストに無いものを落とす（ADR-0103） |
| `infra-code-verify` | 検出の Rego のテストを走らせ、各 deny に違反と非違反のテストがあることを検査 |
| `layer-check` | 層の規則（usecase 直下の block、module の source の向き、attachment 型の親の同居と共存）を HCL のソースで検査する |
| `layer-detect` | Terraform の構成を層の規則で検査し、読んだファイルを独立の走査と突き合わせる |
| `layer-inputs` | 層の検査の入力を、HCL の構文の木とは別の経路で数える |
| `layer-owned` | 層の検査に渡す ADR-0601 決定20 の一覧（ignore_changes に置ける組）を、ADR の表から作る |
| `layer-schema` | 層の検査に渡す AWS Provider の schema の一覧（lock した版ごとの和）を作る |
| `layer-verify` | 層の検査の Rego のテストを走らせ、各 deny に違反と非違反のテストがあることを検査 |
| `moved-check` | 内部の resource address の変更が、同じ変更で moved か removed を持つことを、最初の親の木と比べて検査する |
| `moved-detect` | 最初の親の木と HEAD の木の resource と module の宣言を比べ、消えた宣言の moved・removed を検査する |
| `moved-verify` | moved の検査の Rego のテストを走らせ、各 deny に違反と非違反のテストがあることを検査 |
| `ops-migrate-check` | Terraform の外の AWS の操作の制御ファイル（ops/control.json）の静的な検査 |
| `partitions-drift` | aws_partitions の写しが provider の endpoints の一覧と一致するかを報告（ずれと確認不能で失敗） |
| `resource-order-check` | resource の作成の順序の宣言を、HCL のソースの depends_on で検査する |
| `resource-order-detect` | Terraform の構成の depends_on を順序の宣言と照合し、読んだファイルを独立の走査と突き合わせる |
| `resource-order-verify` | 順序の検査の Rego のテストを走らせ、各 deny に違反と非違反のテストがあることを検査 |
| `root-check` | root が呼ぶ usecase の構成と、backend 設定の不変条件を HCL のソースで検査する |
| `root-detect` | Terraform の構成を root の規則で検査し、読んだファイルと module block を独立の走査と突き合わせる |
| `root-verify` | root の検査の Rego のテストを走らせ、各 deny に違反と非違反のテストがあることを検査 |
| `tf-fmt` | Terraform の書式を整える |
| `tf-fmt-check` | Terraform の書式を検査 |
| `tf-lint` | TFLint で Terraform を検査 |
| `tf-lock-apply` | provider の版の正本（providers/）を root の lock へ写す |
| `tf-lock-check` | root の lock が provider の版の正本（providers/）と同じかを検査 |
| `tf-policy` | Policy Test を実行（Rego のテストと、reference と env の root の plan への適用） |
| `tf-policy-eval` | reference と env の root の plan に Policy を適用する（Rego のテストを除く。CI 用） |
| `tf-providers-lock` | providers/providers.toml から正本の lock を作り直し、root の lock へ写す（Terraform Registry から取得する） |
| `tf-static-check` | TFLint と HCL の Conftest の検査と ops-migrate の制御ファイルの検査をまとめて走らせる（moved-detect を除く） |
| `tf-test` | terraform test を実行（*.tftest.hcl を持つディレクトリ） |
| `tf-validate` | Terraform の構成を検査し、エラーと抑止されない警告で落とす（provider の取得を伴う） |
| `tf-validate-test` | terraform validate と terraform test と bootstrap の plan の期待値の検査をまとめて走らせる |

<!-- END_MAKE_TARGETS terraform/ -->

### `terraform/operation/`

Terraform を動かす入口。`local.mk` は人の手元（AWS へのログイン、env の root の init と plan）、`ci.mk` は
CI（OIDC で role を assume しての plan と apply）。`ops-local.mk` は ops-migrate の手元の経路（ADR-0606 決定19）で、
所有者が break-glass の IAM user の profile で AWS CLI の `sts assume-role` を打って資格情報のファイルを作り、
`scripts/aws/ops-migrate` がそのファイルだけを読む。

検査の起動の表の外にあり、ホストの terraform と AWS CLI を人か CI の role の資格情報で起動する。
`TF_ENV`（資格情報を外す）を経由しない。`local.mk` の init と plan は、`scripts/aws/tf-local` の段
（`local-prepare` が aws で init の値を算出し、`local-init` と `local-plan` が terraform を起動する）を順に起動する。
`ci.mk` の資格情報・plan・apply・lock の解除・lock を残す入口も、`scripts/aws/tf-local` の段（`ci-*`）を順に
起動する。aws・terraform・conftest は段が起動し、make は段の順序だけを持つ。`ci-plan-admin-identity` だけは、Policy の段の後に
`scripts/aws/bootstrap-check` を build し、段 `ci-permissions` がそれを起動して、plan の CI の role の policy の文書を
`bootstrap-check plan-permissions` で評価する。段が要るかは make ではなく `tf-local ci-prepare` が入口の値
（plan・admin・identity）から決め、段が走らなければ `ci-finish` が落とす。管理アカウントへの昇格の plan では、
その前に段 `ci-live-permissions` が、直列化の promotion-lock が名指した先行する apply の版の木を取り出し、その木の
identity root を plan して、その木の評価器で表の全行を CI の role の実際の本文に当てる。昇格かどうかは、
`tf-local ci-prepare` が Pull Request の base（`GITHUB_BASE_REF`）が管理アカウントのデプロイブランチ（分岐の宣言）かで決め、昇格なら `CI_LOCK_*` の
promotion-lock の値を要り、その版が Pull Request の base（`CI_PR_BASE_SHA`）と同じことを確かめる。版の木が評価器を
持たない導入前の版は、Pull Request の木の `bootstrap-check live-drift` で版の plan に CI の変更が無いことを先に確かめ、
その版の `plan-permissions` で評価する。通常の昇格（mode が `normal`）でこの段が通ったときだけ、段 `ci-permissions` は本文の
決まらない policy の延期を許す。回復の昇格（mode が `recovery`）は、promotion-lock を確かめるだけで先行する版の評価を
免除し、延期を許さない。identity root の plan の入口
（`ci-plan-<env>-identity`）と apply の入口（`ci-apply-<env>-identity`）は、
その後に段 `ci-bootstrap-close` を起動して、立ち上げを閉じる順序を判定する。段が要るかは同じく `tf-local ci-prepare` が
入口の値（plan か apply・env・identity）から決め、apply の入口はその段を通った plan だけを当てる。メンバーの identity root の plan の入口は、
その後に段 `ci-bootstrap-close-vpc` を起動し、その env を手放す `removed` block が在るときだけ、集合（`modules/default-regions`）の
各リージョンの既定の VPC を読む。段が要るかは `ci-bootstrap-close` が数えた `removed` block の数で決まり、段が走らなければ `ci-finish` が落とす。Policy の後に足す段は、入口の target が
`CI_AFTER_POLICY` に macro の名前の並びで与える。`ci-apply-admin-identity` は、apply の後に段 `ci-applied-permissions` を起動し、統制の policy の実際の本文と付与を、
apply した構造と `bootstrap-check applied-permissions` で照らす。段が要るかは `tf-local ci-prepare` が入口の値（apply・admin・
identity）から決め、段が走らなければ `ci-finish` が落とす。apply は済んでいるので、失敗の種類は `applied` と書く（revert しない）。
apply の後に足す段は、入口の target が `CI_AFTER_APPLY` に macro の名前の並びで与える。

`bootstrap-check-plan` は、保存した plan を `terraform show -json` で読み、`scripts/aws/bootstrap-check` へ標準入力で
渡して段2-4 の期待値と突き合わせる。plan のパスと標準入力がホストのものなので `RUN_SCRIPT_HOST` で起動し、
`terraform show` は `env -i` で起動して資格情報を渡さない。`PARTIAL` は make の引数でだけ渡せる。
`setup-bootstrap-check-account` は、`setup-aws-login` と同じく `tf-local env-unset` の変数を外し、bootstrap の profile と
identity root の region で `scripts/aws/bootstrap-check account` を起動し、木の根の `TF_BASE` を `-tf-base` で渡す。bootstrap の profile は
`TF_BOOTSTRAP_PROFILE` で、段1-4 にだけ意味を持つ入口（`setup-aws-login`・`setup-bootstrap-admin-identity-init`・`setup-bootstrap-admin-identity-plan`・
`setup-bootstrap-check-account`・`setup/bootstrap.mk`）が使う。Terraform を起動する入口の profile（`TF_LOCAL_PROFILE`）に共通の既定は無い。
`setup-bootstrap-admin-identity-init`・`setup-bootstrap-admin-identity-plan` は `TF_BOOTSTRAP_PROFILE` を既定に使い、CI の各入口は対応する role と同じ名前の profile を
置く（その1行は `scripts/lib/cientry` が検査する）。この2つの入口で `TF_LOCAL_PROFILE` を空にして起動すると、`tf-local` が `-profile` の空で拒む。段をまたぐ入口（`setup-bootstrap-verify`・`ci-trail`・`setup-sso-login`）は
既定の profile を持たず、`PROFILE` を字面のまま渡す。空なら運用機構が aws を起動せずに失敗する（ADR-0702 決定26）。
`setup-bootstrap-verify` は `scripts/aws/bootstrap-check verify` を起動し、`STAGE` と、空でなければ `BOOTSTRAP_EXECUTOR`・`POLICY_SOURCE` を渡す。`POLICY_SOURCE=reference` のときは、`make tf-policy` の出力の置き場（`-out`）も `-reference-dir` で渡す。
aws の起動は bootstrap-check が持つ。
`check-plan-expected` は、`env/admin/identity` の run `check_plan` の mock の plan を、`check-plan.expected` に在るだけの `check-plan-*.expected`（条件つきの期待値）を足したものと `scripts/aws/bootstrap-check plan -mock` で突き合わせる。

<!-- BEGIN_MAKE_TARGETS terraform/operation/ -->

| Target | Description |
| --- | --- |
| `bootstrap-check-plan` | 保存した plan を段2-4 の期待値と突き合わせる（PLAN=&lt;plan のファイル&gt;、段4 のやり直しは PARTIAL=-partial） |
| `ci-apply-admin-identity` | [CI] 管理アカウントの identity root を plan し直し、Policy を通った plan を apply する |
| `ci-apply-admin-workload` | [CI] 管理アカウントの workload root を plan し直し、Policy を通った plan を apply する |
| `ci-apply-dev-identity` | [CI] dev アカウントの identity root を plan し直し、Policy を通った plan を apply する |
| `ci-apply-dev-workload` | [CI] dev アカウントの workload root を plan し直し、Policy を通った plan を apply する |
| `ci-apply-log-archive-identity` | [CI] log-archive アカウントの identity root を plan し直し、Policy を通った plan を apply する |
| `ci-apply-log-archive-workload` | [CI] log-archive アカウントの workload root を plan し直し、Policy を通った plan を apply する |
| `ci-apply-prd-identity` | [CI] prd アカウントの identity root を plan し直し、Policy を通った plan を apply する |
| `ci-apply-prd-workload` | [CI] prd アカウントの workload root を plan し直し、Policy を通った plan を apply する |
| `ci-apply-security-identity` | [CI] security アカウントの identity root を plan し直し、Policy を通った plan を apply する |
| `ci-apply-security-workload` | [CI] security アカウントの workload root を plan し直し、Policy を通った plan を apply する |
| `ci-apply-stg-identity` | [CI] stg アカウントの identity root を plan し直し、Policy を通った plan を apply する |
| `ci-apply-stg-workload` | [CI] stg アカウントの workload root を plan し直し、Policy を通った plan を apply する |
| `ci-assume-denied` | [CI] CI_ENV の plan の job の OIDC token で、pull_request で起動しない種別の role の assume がすべて拒否されることを確かめる |
| `ci-aws-credentials` | [CI] OIDC で CI_ENV の CI_ROLE の role を assume し、profile に資格情報を置く |
| `ci-drift-admin-identity` | [CI] 管理アカウントの identity root をデプロイブランチの木で plan し、drift を判定する |
| `ci-drift-admin-workload` | [CI] 管理アカウントの workload root をデプロイブランチの木で plan し、drift を判定する |
| `ci-drift-dev-identity` | [CI] dev アカウントの identity root をデプロイブランチの木で plan し、drift を判定する |
| `ci-drift-dev-workload` | [CI] dev アカウントの workload root をデプロイブランチの木で plan し、drift を判定する |
| `ci-drift-log-archive-identity` | [CI] log-archive アカウントの identity root をデプロイブランチの木で plan し、drift を判定する |
| `ci-drift-log-archive-workload` | [CI] log-archive アカウントの workload root をデプロイブランチの木で plan し、drift を判定する |
| `ci-drift-prd-identity` | [CI] prd アカウントの identity root をデプロイブランチの木で plan し、drift を判定する |
| `ci-drift-prd-workload` | [CI] prd アカウントの workload root をデプロイブランチの木で plan し、drift を判定する |
| `ci-drift-security-identity` | [CI] security アカウントの identity root をデプロイブランチの木で plan し、drift を判定する |
| `ci-drift-security-workload` | [CI] security アカウントの workload root をデプロイブランチの木で plan し、drift を判定する |
| `ci-drift-stg-identity` | [CI] stg アカウントの identity root をデプロイブランチの木で plan し、drift を判定する |
| `ci-drift-stg-workload` | [CI] stg アカウントの workload root をデプロイブランチの木で plan し、drift を判定する |
| `ci-hold-admin-identity` | [CI] 管理アカウントの identity root の state に lock を取り、外さずに残す（bootstrap 段5 の lock の解除の試行） |
| `ci-hold-admin-workload` | [CI] 管理アカウントの workload root の state に lock を取り、外さずに残す（bootstrap 段5 の lock の解除の試行） |
| `ci-hold-dev-identity` | [CI] dev アカウントの identity root の state に lock を取り、外さずに残す（lock の解除の試行） |
| `ci-hold-dev-workload` | [CI] dev アカウントの workload root の state に lock を取り、外さずに残す（lock の解除の試行） |
| `ci-hold-log-archive-identity` | [CI] log-archive アカウントの identity root の state に lock を取り、外さずに残す（lock の解除の試行） |
| `ci-hold-log-archive-workload` | [CI] log-archive アカウントの workload root の state に lock を取り、外さずに残す（lock の解除の試行） |
| `ci-hold-prd-identity` | [CI] prd アカウントの identity root の state に lock を取り、外さずに残す（lock の解除の試行） |
| `ci-hold-prd-workload` | [CI] prd アカウントの workload root の state に lock を取り、外さずに残す（lock の解除の試行） |
| `ci-hold-security-identity` | [CI] security アカウントの identity root の state に lock を取り、外さずに残す（lock の解除の試行） |
| `ci-hold-security-workload` | [CI] security アカウントの workload root の state に lock を取り、外さずに残す（lock の解除の試行） |
| `ci-hold-stg-identity` | [CI] stg アカウントの identity root の state に lock を取り、外さずに残す（lock の解除の試行） |
| `ci-hold-stg-workload` | [CI] stg アカウントの workload root の state に lock を取り、外さずに残す（lock の解除の試行） |
| `ci-opsapply-admin` | [CI] 管理アカウントで、承認した manifest の行を実行し、意図と結果を記録する |
| `ci-opsapply-dev` | [CI] dev アカウントで、承認した manifest の行を実行し、意図と結果を記録する |
| `ci-opsapply-log-archive` | [CI] log-archive アカウントで、承認した manifest の行を実行し、意図と結果を記録する |
| `ci-opsapply-prd` | [CI] prd アカウントで、承認した manifest の行を実行し、意図と結果を記録する |
| `ci-opsapply-security` | [CI] security アカウントで、承認した manifest の行を実行し、意図と結果を記録する |
| `ci-opsapply-stg` | [CI] stg アカウントで、承認した manifest の行を実行し、意図と結果を記録する |
| `ci-opsplan-admin` | [CI] 管理アカウントで、Terraform の外の AWS の書き込みの manifest を読み取りだけで作り、記録の Bucket に置く |
| `ci-opsplan-dev` | [CI] dev アカウントで、Terraform の外の AWS の書き込みの manifest を読み取りだけで作り、記録の Bucket に置く |
| `ci-opsplan-log-archive` | [CI] log-archive アカウントで、Terraform の外の AWS の書き込みの manifest を読み取りだけで作り、記録の Bucket に置く |
| `ci-opsplan-prd` | [CI] prd アカウントで、Terraform の外の AWS の書き込みの manifest を読み取りだけで作り、記録の Bucket に置く |
| `ci-opsplan-security` | [CI] security アカウントで、Terraform の外の AWS の書き込みの manifest を読み取りだけで作り、記録の Bucket に置く |
| `ci-opsplan-stg` | [CI] stg アカウントで、Terraform の外の AWS の書き込みの manifest を読み取りだけで作り、記録の Bucket に置く |
| `ci-opsverify-admin` | [CI] 管理アカウントで、記録を CloudTrail の管理 event と照らす |
| `ci-opsverify-dev` | [CI] dev アカウントで、記録を CloudTrail の管理 event と照らす |
| `ci-opsverify-log-archive` | [CI] log-archive アカウントで、記録を CloudTrail の管理 event と照らす |
| `ci-opsverify-prd` | [CI] prd アカウントで、記録を CloudTrail の管理 event と照らす |
| `ci-opsverify-security` | [CI] security アカウントで、記録を CloudTrail の管理 event と照らす |
| `ci-opsverify-stg` | [CI] stg アカウントで、記録を CloudTrail の管理 event と照らす |
| `ci-plan-admin-identity` | [CI] 管理アカウントの identity root を plan し、全文を plan の出力の Bucket に置く |
| `ci-plan-admin-workload` | [CI] 管理アカウントの workload root を plan し、全文を plan の出力の Bucket に置く |
| `ci-plan-dev-identity` | [CI] dev アカウントの identity root を plan し、全文を plan の出力の Bucket に置く |
| `ci-plan-dev-workload` | [CI] dev アカウントの workload root を plan し、全文を plan の出力の Bucket に置く |
| `ci-plan-log-archive-identity` | [CI] log-archive アカウントの identity root を plan し、全文を plan の出力の Bucket に置く |
| `ci-plan-log-archive-workload` | [CI] log-archive アカウントの workload root を plan し、全文を plan の出力の Bucket に置く |
| `ci-plan-prd-identity` | [CI] prd アカウントの identity root を plan し、全文を plan の出力の Bucket に置く |
| `ci-plan-prd-workload` | [CI] prd アカウントの workload root を plan し、全文を plan の出力の Bucket に置く |
| `ci-plan-security-identity` | [CI] security アカウントの identity root を plan し、全文を plan の出力の Bucket に置く |
| `ci-plan-security-workload` | [CI] security アカウントの workload root を plan し、全文を plan の出力の Bucket に置く |
| `ci-plan-stg-identity` | [CI] stg アカウントの identity root を plan し、全文を plan の出力の Bucket に置く |
| `ci-plan-stg-workload` | [CI] stg アカウントの workload root を plan し、全文を plan の出力の Bucket に置く |
| `ci-reimport-admin-identity` | [CI] 管理アカウントの identity root の state で、回復の対象として宣言された taint を外す（AWS 側は変えない） |
| `ci-reimport-admin-workload` | [CI] 管理アカウントの workload root の state に、taint された VPC Block Public Access を取り込み直す（AWS 側は変えない） |
| `ci-reimport-dev-workload` | [CI] dev アカウントの workload root の state に、taint された VPC Block Public Access を取り込み直す（AWS 側は変えない） |
| `ci-reimport-log-archive-workload` | [CI] log-archive アカウントの workload root の state に、taint された VPC Block Public Access を取り込み直す（AWS 側は変えない） |
| `ci-reimport-prd-workload` | [CI] prd アカウントの workload root の state に、taint された VPC Block Public Access を取り込み直す（AWS 側は変えない） |
| `ci-reimport-security-workload` | [CI] security アカウントの workload root の state に、taint された VPC Block Public Access を取り込み直す（AWS 側は変えない） |
| `ci-reimport-stg-workload` | [CI] stg アカウントの workload root の state に、taint された VPC Block Public Access を取り込み直す（AWS 側は変えない） |
| `ci-report-drift` | [CI] drift の job の結果（CI_NEEDS）と開いている issue から、issue の本文・開閉・通知を決める |
| `ci-report-drift-records` | [CI] drift の job の outputs（CI_NEEDS）から、plan した commit と木と判定の記録を書く |
| `ci-target-drift` | [CI] CI_ENV のデプロイブランチの先頭の commit と、その木が drift の入口を持つか（昇格の済み）を GITHUB_OUTPUT に書く |
| `ci-trail` | CI の run が AWS で拒まれた・失敗した呼び出しを CloudTrail から引く（PROFILE=&lt;読み取り専用の主体の profile&gt; RUN=&lt;run ID&gt; ATTEMPT=&lt;n&gt;、24時間より前の run は SINCE=&lt;Go の期間。例 72h&gt;、メンバーは MEMBER_PROFILE=） |
| `ci-unlock-admin-identity` | [CI] 管理アカウントの identity root の state に、apply の job の timeout を超えて残った lock を外す |
| `ci-unlock-admin-workload` | [CI] 管理アカウントの workload root の state に、apply の job の timeout を超えて残った lock を外す |
| `ci-unlock-dev-identity` | [CI] dev アカウントの identity root の state に、apply の job の timeout を超えて残った lock を外す |
| `ci-unlock-dev-workload` | [CI] dev アカウントの workload root の state に、apply の job の timeout を超えて残った lock を外す |
| `ci-unlock-log-archive-identity` | [CI] log-archive アカウントの identity root の state に、apply の job の timeout を超えて残った lock を外す |
| `ci-unlock-log-archive-workload` | [CI] log-archive アカウントの workload root の state に、apply の job の timeout を超えて残った lock を外す |
| `ci-unlock-prd-identity` | [CI] prd アカウントの identity root の state に、apply の job の timeout を超えて残った lock を外す |
| `ci-unlock-prd-workload` | [CI] prd アカウントの workload root の state に、apply の job の timeout を超えて残った lock を外す |
| `ci-unlock-security-identity` | [CI] security アカウントの identity root の state に、apply の job の timeout を超えて残った lock を外す |
| `ci-unlock-security-workload` | [CI] security アカウントの workload root の state に、apply の job の timeout を超えて残った lock を外す |
| `ci-unlock-stg-identity` | [CI] stg アカウントの identity root の state に、apply の job の timeout を超えて残った lock を外す |
| `ci-unlock-stg-workload` | [CI] stg アカウントの workload root の state に、apply の job の timeout を超えて残った lock を外す |
| `ops-migrate-local-apply` | [所有者] 手元の経路: 新しい資格情報で、承認した digest と版 ID の manifest を、確認の打ち込みの後に実行する。採用の試験では STOP_AFTER_ACCEPT=&lt;行&gt; で受理の直後に止め、資格情報のファイルを残す（PROFILE= ENV= ACCOUNT= EXECUTION_ID= LEDGER_BUCKET= REGION= REPO= MANIFEST_KEY= DIGEST= VERSION_ID=） |
| `ops-migrate-local-outside-request` | [所有者] 採用の試験: 止めた apply の資格情報で、機構を通らない読み取り（sns list-topics の1頁）を1つ送る。照合がそれを承認行の無い要求として挙げることを見る（CREDENTIALS=&lt;apply が残した tmp/ops-local の下のファイル&gt; REGION=） |
| `ops-migrate-local-plan` | [所有者] 手元の経路: break-glass の role で移行のファイルを plan し、manifest を手元の経路の記録の Bucket（ops-local）に置く（PROFILE=&lt;break-glass の user の profile&gt; ENV= ACCOUNT= EXECUTION_ID= LEDGER_BUCKET=&lt;手元の経路の記録の Bucket&gt; REGION= REGIONS= MIGRATION= TRIGGER=&lt;scp-denied\|ci-unreachable\|adoption-test&gt; TRIGGER_BASIS= REPO=&lt;owner&gt;/&lt;repo&gt;） |
| `ops-migrate-local-verify` | [所有者] 手元の経路: 新しい資格情報で、CloudTrail の管理 event を記録と照らす。apply の終わりから15分以上たってから起動する（PROFILE= ENV= ACCOUNT= EXECUTION_ID= LEDGER_BUCKET= REGION= MANIFEST_KEY= LEDGER_KEY_ARN=&lt;手元の経路の記録の鍵&gt;） |
| `setup-aws-login` | bootstrap のプロファイル（tabp-bootstrap）で aws login する |
| `setup-bootstrap-admin-identity-init` | 段2-4: 管理アカウントの identity root を state Bucket の backend で init する（要 make setup-aws-login） |
| `setup-bootstrap-admin-identity-plan` | 段2-4: 管理アカウントの identity root を lock を取らずに plan し、出力を tmp/plan/ に残す（要 make setup-aws-login） |
| `setup-bootstrap-check-account` | アカウントの準備（1-0 から 2-4）を一時 IAM user の資格情報で読んで確かめる（要 make setup-aws-login） |
| `setup-bootstrap-verify` | bootstrap の段の確認を実環境を読んで行う（PROFILE=&lt;profile&gt; STAGE=&lt;stage1\|before-apply\|stage4\|permissions\|stage5\|output-policy\|iam-users&gt;、段4 は BOOTSTRAP_EXECUTOR=、output-policy は POLICY_SOURCE=） |
| `setup-sso-login` | IAM Identity Center の profile で aws sso login する（PROFILE=&lt;profile&gt;） |

<!-- END_MAKE_TARGETS terraform/operation/ -->

### `setup/`

手順書の、人が実行する確認と手順の実行の入口。手順書ごとに `.mk` を1つ置き、入口の名前は
`setup-<手順書>-<手順>` と、読み取りだけの `-check` とする。`local.mk` の `setup-bootstrap-check-account` と同じく
`tf-local env-unset` の変数を外し、`PROFILE`（`bootstrap.mk` は bootstrap の profile）と identity root の region で
`scripts/aws/setup` を起動する。`ops-notification.mk`・`dns-zone.mk`・`account-baseline.mk`・`finops.mk` は各アカウントで行う手順で、region は `ENV` の
workload root（`env/<ENV>`）の provider の region とし（`account-baseline.mk` の既定の VPC の2つの入口だけは、立ち上げの間に在る identity root（`env/<ENV>/identity`））、`ENV` を `-env` にも渡す。`finops.mk` は `-usecase` に、アカウントの確かめに使う Topic の名前を持つ `usecases/ops-notification` を渡す。`audit-evidence.mk` は log-archive の保管庫と Config の受けの Bucket の読み取りだけの確認と、複製に失敗した版を運ぶ job の作成で、
region と確認の `-usecase` を log-archive の workload root（`env/log-archive`）とし、`PROFILE` を入口ごとに log-archive か管理アカウントの profile にする。
`ops-ledger.mk` は log-archive の記録の鍵と Bucket の読み取りだけの確認と、その値を ops の environment の secret に置く手順（`env-secrets`）で、region と `-usecase` を `audit-evidence.mk` と同じ `env/log-archive` とし、log-archive の profile を `PROFILE` で、`env-secrets` は加えて `ENVIRONMENTS`・`REPO` と省ける `REPLACE` を受ける。
人が渡す値（organization-baseline の `PROFILE`・`ORG_PROFILE`・`DENY_PROFILES`・`MEMBER_ENV`・`OU`・`REPORT_ID`・`IDC_USER`・`ENVIRONMENTS`・`REPO`、bootstrap の `ENVIRONMENTS`・`REPO`、
ops-notification・account-baseline・finops の `PROFILE`・`ENV`、dns-zone の `PROFILE`・`ENV`・`ZONE`、audit-evidence の `PROFILE`・`SINCE`、ops-ledger の `PROFILE`・`ENVIRONMENTS`・`REPO`）はレシピの本文に埋めず、
`literal_value` で字面のまま環境変数にして渡す。
`security-tooling.mk` は security のアカウントで行う手順で、region と `-usecase` を security の workload root（`env/security`）と `usecases/security-tooling` に固定し、`PROFILE` を受ける（`notification-check` は security を読める profile、`sample-findings` と `alarm-notify` は security の break-glass の role の profile、`dlq-read` は読み手の permission set の profile）。`macie-members` は加えて管理アカウントの `ORG_PROFILE` を、`alarm-notify` は省ける `KIND` を受ける。
`service-handoff.mk` はサービス基盤のリポジトリへの引き渡しで、払い出しを持つ env のアカウントの profile を `PROFILE` で、`ENV` と受け側の `REPO` を受け、region を `ENV` の identity root（`env/<ENV>/identity`）の provider の region とする。`-check` は加えて `SINCE`（set が出した基準の時刻）を受け、空でも字面のまま渡す（空と書式の判定は `scripts/aws/setup` が持つ）。`PROFILE`・`ENV`・`REPO`・`SINCE` は `literal_value` で渡す。
3.15 の `ec2-report`・`-check`・`-cancel` は、管理アカウントの account status report の role（`<project>-ec2-report`）の profile を受ける。
`ec2-report` と `-check` は `MEMBER_ENV` か `OU` のちょうど1つを、`-check` は加えて `ec2-report` が出した ReportId を `REPORT_ID` で受ける。
3.15 の手順3 の `ec2-impact` は、`MEMBER_ENV` のメンバーアカウントの read-only の permission set の profile を `PROFILE` で、資格情報のアカウントの ID を組織から引く管理アカウントの read-only の permission set の profile を `ORG_PROFILE` で、`MEMBER_ENV` と受ける。
3.15 の手順5 の `ec2-defaults-check` は、`ec2-impact` と同じ `PROFILE`・`ORG_PROFILE`・`MEMBER_ENV` を受け、`IDS` を受けない。
3.12 の手順9 の `output-read-check` は、`MEMBER_ENV` のアカウントの `terraform-plan` の permission set の一時の profile を `PROFILE` で、全文を読めないことを確かめる相手の profile をコンマ区切りの `DENY_PROFILES` で受け、region を `MEMBER_ENV` の identity root（`env/<MEMBER_ENV>/identity`）の provider の region にする。
`IDS` と `REPLACE` は `1` のときだけ効く。書き込みの前の確かめ・差分・確認の入力と aws・gh の起動は `scripts/aws/setup` が持つ
（0702 決定26・27）。端末からの入力を読むので、ホストで起動する。

<!-- BEGIN_MAKE_TARGETS setup/ -->

| Target | Description |
| --- | --- |
| `setup-account-baseline-default-vpc-check` | 既定の VPC の削除の前後: 既定で有効な全リージョンの既定の VPC と依存を読み、消すリージョン・書かないリージョン・読めないリージョンを出す。書かない（PROFILE=&lt;profile&gt; ENV=&lt;env&gt;） |
| `setup-account-baseline-default-vpc-delete` | 既定の VPC の一度だけの削除: 依存の無いリージョンの既定の subnet・IGW・既定の VPC を、打ち込みの後に消して読み直す（PROFILE=&lt;EC2 に書ける profile。メンバーは break-glass&gt; ENV=&lt;env&gt;） |
| `setup-account-baseline-preflight-check` | 配線の前: Config の service-linked role が無く、Config を置く使うリージョン（provider のリージョンと us-east-1）のそれぞれに recorder と delivery channel が無い（PROFILE=&lt;そのアカウントの profile&gt; ENV=&lt;env&gt;） |
| `setup-account-baseline-security-contact` | 配線の前: 代替の連絡先の parameter を、伏せて打ち込んだ値で置く（PROFILE=&lt;profile&gt; ENV=&lt;env&gt;） |
| `setup-audit-evidence-config-replication-retry` | 複製の失敗の後: 受けの Bucket の複製の状態が FAILED の版を保管庫へ運ぶ S3 Batch Replication の job を作る（PROFILE=&lt;log-archive の break-glass の role の profile&gt;） |
| `setup-audit-evidence-config-replication-retry-check` | 複製の失敗の後: config-replication-retry が作った最新の job が Complete で、失敗した task が無く、運んだ版が在る（PROFILE=&lt;log-archive の read-only の profile&gt;） |
| `setup-audit-evidence-describe-key-check` | 書き手の前の確認: 管理アカウントから証跡の鍵の DescribeKey が alias の ARN では通り、key の ARN では拒まれる（PROFILE=&lt;管理アカウントの read-only の profile&gt;） |
| `setup-audit-evidence-guardduty-replication-backfill` | GuardDuty の複製のルールが無い間に届いた版の後: 受けの Bucket の、複製の状態を持たない版を版ごとに出してから、保管庫へ運ぶ S3 Batch Replication の job を作る（PROFILE=&lt;log-archive の break-glass の role の profile&gt;） |
| `setup-audit-evidence-guardduty-replication-backfill-check` | GuardDuty の複製のルールが無い間に届いた版の後: guardduty-replication-backfill が作った最新の job が Complete で、受けの Bucket の版ごとに複製の状態が COMPLETED で、保管庫の replica が Object Lock の保持を持つ（PROFILE=&lt;log-archive の read-only の profile&gt;） |
| `setup-audit-evidence-guardduty-replication-retry` | GuardDuty の受けの Bucket の複製の失敗の後: 複製の状態が FAILED の版を保管庫へ運ぶ S3 Batch Replication の job を作る（PROFILE=&lt;log-archive の break-glass の role の profile&gt;） |
| `setup-audit-evidence-guardduty-replication-retry-check` | GuardDuty の受けの Bucket の複製の失敗の後: guardduty-replication-retry が作った最新の job が Complete で、失敗した task が無く、運んだ版が在る（PROFILE=&lt;log-archive の read-only の profile&gt;） |
| `setup-audit-evidence-guardduty-retire-drain-check` | finding のアカウントを外す前: GuardDuty の受けの Bucket の、その env のアカウントの prefix の下の現行・非現行の版（0 byte の版を含む）を終わりまで読み、どれも複製の状態が COMPLETED で、保管庫に同じ key と version ID の replica が COMPLIANCE の期限内の保持付きで在る（PROFILE=&lt;log-archive の read-only の profile&gt; ENV=&lt;外す env&gt;） |
| `setup-audit-evidence-guardduty-retire-removal-check` | workload root が finding のアカウントを外した昇格の後: その env の複製の失敗と滞りの alarm が無く、残すアカウントの複製のルールと、名前の接頭辞で metric・composite・log の種類とも読んだ複製の alarm（ほかの alarm が無く、どれもそのルールの metric を見る）が宣言と一致し、外した env のほかの prefix がどれも複製のルールに運ばれる（PROFILE=&lt;log-archive の read-only の profile&gt; ENV=&lt;外した env&gt;） |
| `setup-audit-evidence-vault-check` | 書き手の前の確認: 保管庫の Object Lock の既定の保持・Bucket Policy の文・配信の途絶の alarm・アクセスログの delivery と、Config と GuardDuty の受けの Bucket の Object Lock・Bucket Policy の文・複製のルール・複製の alarm、GuardDuty の folder（PROFILE=&lt;log-archive の read-only の profile&gt;） |
| `setup-audit-evidence-writer-check` | 書き手の後の確認: 組織の trail が配信した object の保持と、Config の配信元の env ごとの、受けの Bucket に配信した object と保管庫の replica の保持（COMPLIANCE で期限が作成から retention_days の日数以上）、宣言と Bucket Policy の配信元の一致、複製の失敗と滞りの alarm が ALARM でなく、配信の途絶の alarm が OK（PROFILE=&lt;log-archive の read-only の profile&gt;、Config の配信を時刻以後に限るなら SINCE=&lt;UTC の時刻&gt;） |
| `setup-bootstrap-anomaly-tag` | 2-4: AWS services monitor とその通知に tag &lt;project&gt;:bootstrap を付ける |
| `setup-bootstrap-contacts` | 2-1: 主の連絡先と、BILLING・OPERATIONS・SECURITY の代替連絡先を入力して置く |
| `setup-bootstrap-env-secrets` | 段4・段5: admin の environment に secret AWS_ACCOUNT_ID（資格情報のアカウントの ID）を置く。在れば書かない（ENVIRONMENTS=&lt;env&gt;[,&lt;env&gt;...] REPO=&lt;owner&gt;/&lt;repo&gt;、置き直すなら REPLACE=1） |
| `setup-dns-zone-delegation-values` | 3.2: 子の zone の NS と DS を、prd の delegations に書く形で出す（PROFILE=&lt;そのアカウントの profile&gt; ENV=&lt;dev か stg&gt; ZONE=&lt;zone の名前&gt;、DS に12桁続く数字が在れば IDS=1） |
| `setup-dns-zone-ksk-activate` | 4 手順3: ACTION_NEEDED の KSK を、KMS の鍵が要件に合うときだけ有効に戻す（PROFILE=&lt;profile&gt; ENV=&lt;env&gt; ZONE=&lt;zone&gt;） |
| `setup-dns-zone-registrar-ds` | 3.4: registrar の NS の切り替えが行き渡った後に、Route 53 Domains の registrar に KSK の DS を足す（PROFILE=&lt;prd の profile&gt; ENV=prd ZONE=&lt;apex_domain&gt;） |
| `setup-dns-zone-registrar-ns` | 3.4: Route 53 Domains の registrar の NS を zone の NS に替える（PROFILE=&lt;prd の profile&gt; ENV=prd ZONE=&lt;apex_domain&gt;） |
| `setup-dns-zone-signing-check` | 3.5・4 の確認: 署名が SIGNING で、KSK がただ1つ ACTIVE で、その KMS の鍵が要件に合う（PROFILE=&lt;profile&gt; ENV=&lt;env&gt; ZONE=&lt;zone&gt;） |
| `setup-finops-preflight-check` | 配線の前: そのアカウントに env の ops-notification の Topic が在り、anomaly monitor と subscription と予算が無い（PROFILE=&lt;そのアカウントの read-only の profile&gt; ENV=&lt;メンバーの env&gt;） |
| `setup-ops-ledger-env-secrets` | ops-migrate の CI の経路: ops の environment に secret OPS_LEDGER_BUCKET（照合の environment には OPS_LEDGER_KEY_ARN も）を、log-archive の記録の Bucket の名前と、鍵の alias が指す鍵から置く。在れば書かない（PROFILE=&lt;log-archive の read-only の profile&gt; ENVIRONMENTS=&lt;env&gt;-ops-&lt;plan\|apply\|verify&gt;[,...] REPO=&lt;owner&gt;/&lt;repo&gt;、置き直すなら REPLACE=1） |
| `setup-ops-ledger-stage2-check` | identity root の段2 の前: 記録の鍵の alias が Enabled の鍵を指し、Key Policy が local ops_envs の log-archive のほかの env のアカウントの root に alias を指した DescribeKey だけを許し、記録の Bucket の既定の保持が COMPLIANCE・retention_days の日数（PROFILE=&lt;log-archive の read-only の profile&gt;） |
| `setup-ops-notification-chatbot-role-check` | 1 の前提: Chatbot の service-linked role が在る（PROFILE=&lt;そのアカウントの profile&gt; ENV=&lt;env&gt;） |
| `setup-ops-notification-resubscribe` | 3.4 手順2: 購読の無い Topic を Chatbot の構成から外して保存し、足し直して保存する（PROFILE=&lt;profile&gt; ENV=&lt;env&gt;） |
| `setup-ops-notification-subscriptions-check` | 3.4 手順1: provider の region の Topic と、env の root が置くなら us-east-1 の Topic のそれぞれに Chatbot の購読がちょうど1つ在る（PROFILE=&lt;profile&gt; ENV=&lt;env&gt;） |
| `setup-ops-notification-us-east-1-retire` | 4 の確かめ: 旧い us-east-1 の Topic・鍵・alias の撤去の残りを break-glass で読む。書かない（PROFILES="&lt;env&gt;=&lt;break-glass の profile&gt; ..."） |
| `setup-ops-notification-workspace-check` | 3.2 手順4・3.3 手順1: ENABLED の Slack の workspace が在り、その team ID を出す（PROFILE=&lt;profile&gt; ENV=&lt;env&gt;） |
| `setup-organization-baseline-account-ids-restore` | 3.19 手順1: 消えたアカウントの ID の一覧の parameter を、宣言と同じ形で置き直す（PROFILE=&lt;管理アカウントの profile&gt;、ID を伏せずに出すなら IDS=1） |
| `setup-organization-baseline-account-quota-check` | 3.8 手順2: アカウント数の上限が、在るアカウントと作るアカウントの計以上である（PROFILE=&lt;profile&gt;） |
| `setup-organization-baseline-break-glass-check` | 3.4 の確認: パスワードと FIDO の MFA だけが在り、TOTP とアクセスキーが無く、password policy が宣言どおりである（PROFILE=&lt;profile&gt;） |
| `setup-organization-baseline-break-glass-login` | 3.4 手順1: パスワードの無い break-glass の user に、伏せて打ち込んだパスワードを置く（PROFILE=&lt;profile&gt;） |
| `setup-organization-baseline-break-glass-usage-check` | 3.6 の忘れ: break-glass の user のサインインと role の引き受けが45日以内である（PROFILE=&lt;profile&gt;） |
| `setup-organization-baseline-delegated-admin-check` | 3.9 の昇格の後: サービスの主体のそれぞれで、委任管理者が security のアカウントだけである（PROFILE=&lt;profile&gt;） |
| `setup-organization-baseline-ec2-defaults-check` | 3.15 手順5: ec2-defaults を付けた後に、課した値と管理主体を、メンバーアカウントの使えるリージョンのうち使うリージョンで確かめる（PROFILE=&lt;そのアカウントの read-only の profile&gt;、ORG_PROFILE=&lt;管理アカウントの read-only の profile&gt;、MEMBER_ENV=&lt;env&gt;） |
| `setup-organization-baseline-ec2-impact` | 3.15 手順3: ec2-defaults を付けると変わって困る resource を、メンバーアカウントの使えるリージョンのうち使うリージョンで読む（PROFILE=&lt;そのアカウントの read-only の profile&gt;、ORG_PROFILE=&lt;管理アカウントの read-only の profile&gt;、MEMBER_ENV=&lt;env&gt;、ID を伏せずに出すなら IDS=1） |
| `setup-organization-baseline-ec2-report` | 3.15 手順1: EC2 の account status report を始め、ReportId を出す（PROFILE=&lt;report の role の profile&gt;、MEMBER_ENV=&lt;env&gt; か OU=&lt;Root の直下の OU 名&gt; のちょうど1つ、ReportId を伏せずに出すなら IDS=1） |
| `setup-organization-baseline-ec2-report-cancel` | 3.15: 走っている account status report を止める（PROFILE=&lt;report の role の profile&gt;、ReportId を伏せずに出すなら IDS=1） |
| `setup-organization-baseline-ec2-report-check` | 3.15 手順2: report の終わりを待ち、要約を ec2-defaults と突き合わせる（PROFILE=&lt;report の role の profile&gt;、ec2-report と同じ MEMBER_ENV か OU、REPORT_ID=&lt;ec2-report が出した ReportId&gt;） |
| `setup-organization-baseline-guardduty-check` | GuardDuty の有効化の policy を付けた後: Root の型、付け先（宣言の OU と、直に付く管理アカウント）と覆うアカウント、範囲のアカウントと管理アカウントの実効の policy のリージョンと保護プランが宣言どおりで、範囲の外に実効の policy が無い（PROFILE=&lt;管理アカウントの profile&gt;） |
| `setup-organization-baseline-guardduty-member-check` | GuardDuty のアカウントの側（メンバーと管理アカウント）: 宣言のリージョンのそれぞれに detector がちょうど1つ ENABLED で在り、宣言の保護プランと Runtime Monitoring の agent の管理が ENABLED で、service-linked role が在る（PROFILE=&lt;そのアカウントの read-only の profile&gt;、MEMBER_ENV=&lt;env。管理アカウントは admin&gt;） |
| `setup-organization-baseline-identity-center-check` | 3.3 手順1 の確認: 組織の管理アカウントの Identity Center のインスタンスが ACTIVE でただ1つ在る（PROFILE=&lt;profile&gt;） |
| `setup-organization-baseline-identity-center-principals` | 3.3 手順6: 割当の主体の parameter を、label と user 名・group 名から ID を引いて置き直す（PROFILE=&lt;profile&gt; IDC_USERS=&lt;label&gt;=&lt;user 名&gt;[,...] IDC_GROUPS=&lt;label&gt;=&lt;group 名&gt;[,...]） |
| `setup-organization-baseline-identity-center-user-check` | 3.3 手順4 の確認: user が在り、その ID を出す。user の名前に環境の接尾辞が無い（PROFILE=&lt;profile&gt; IDC_USER=&lt;user 名&gt;） |
| `setup-organization-baseline-inspector-check` | Inspector の有効化の policy を付けた後: 付け先と覆うアカウント、実効の policy、関連づけ、scan type ごとの状態が宣言どおりである（PROFILE=&lt;security の read-only の profile&gt;、ORG_PROFILE=&lt;管理アカウントの profile&gt;） |
| `setup-organization-baseline-inspector-member-status` | Inspector のメンバーの側の観測。service-linked role の有無と、リージョンごとの registry のスキャンの設定を、判定せずに出す（PROFILE=&lt;そのアカウントの read-only の profile&gt;、MEMBER_ENV=&lt;env&gt;） |
| `setup-organization-baseline-inspector-preflight-check` | 3.9: Inspector を Organizations の policy で配る前提。信頼アクセスが有効で、委任管理者が宣言の委任先のアカウントだけで、管理アカウントに service-linked role が在る（PROFILE=&lt;管理アカウントの profile&gt;） |
| `setup-organization-baseline-inspector-status` | Inspector の有効化の policy を付ける前と後の観測。関連づけ・scan type ごとの状態・自動の有効化・実効の policy の有無を、判定せずに出す（PROFILE=&lt;security の read-only の profile&gt;、ORG_PROFILE=&lt;管理アカウントの profile&gt;） |
| `setup-organization-baseline-member-accounts-check` | 3.8 手順4.1: メンバーアカウントが期待する OU に ACTIVE で在り、共有のアカウントの ID の parameter の env ごとの ID がそのアカウントを指す（PROFILE=&lt;profile&gt;、取り込みの ID は IDS=1） |
| `setup-organization-baseline-member-email-update` | 3.8 末尾: アカウントのメールを AWS の側で変え、parameter を合わせる（PROFILE=&lt;profile&gt; MEMBER_ENV=&lt;env&gt;） |
| `setup-organization-baseline-member-emails` | 3.8 手順3: メンバーアカウントのメールを env ごとに入力して parameter に置く（PROFILE=&lt;管理アカウントの profile&gt;） |
| `setup-organization-baseline-member-emails-check` | 3.8 手順3 の確認: メールの parameter が env の一覧と在るアカウントに合う（PROFILE=&lt;profile&gt;） |
| `setup-organization-baseline-member-env-secrets` | メンバーの立ち上げ: メンバーの environment に secret AWS_ACCOUNT_ID（組織の &lt;project&gt;-&lt;env&gt; のアカウントの ID。admin の environment は組織の管理アカウントの ID）を置く。在れば書かない（PROFILE=&lt;管理アカウントの profile&gt; ENVIRONMENTS=&lt;env&gt;[,&lt;env&gt;...] REPO=&lt;owner&gt;/&lt;repo&gt;、置き直すなら REPLACE=1） |
| `setup-organization-baseline-organization-check` | 3.2: 組織の機能、Root の policy の種類、Root の直下の OU、IAM の組織の機能が宣言どおりである（PROFILE=&lt;profile&gt;） |
| `setup-organization-baseline-output-read-check` | 3.12 手順9: MEMBER_ENV のアカウントで、plan と apply の出力の全文を terraform-plan の role が取り出せ、DENY_PROFILES の role が AccessDenied で読めず、terraform-plan の role が identity root の state を読めない（PROFILE=&lt;terraform-plan の一時の profile&gt;、DENY_PROFILES=&lt;そのアカウントの read-only の profile&gt;[,&lt;管理アカウントでは organization_admin の一時の profile&gt;]、MEMBER_ENV=&lt;env&gt;） |
| `setup-organization-baseline-ram-sharing` | 3.11: RAM の組織との共有を有効にする（PROFILE=&lt;profile&gt;） |
| `setup-organization-baseline-ram-sharing-check` | 3.11 の確認: RAM の組織との共有が有効で、その service-linked role が在る（PROFILE=&lt;profile&gt;） |
| `setup-organization-baseline-service-access` | 3.9: サービスの信頼アクセス（CloudTrail・Config・Access Analyzer・EC2）を有効にする（PROFILE=&lt;profile&gt;） |
| `setup-organization-baseline-service-access-check` | 3.9 の確認: サービスの信頼アクセス（CloudTrail・Config・Access Analyzer・EC2）がすべて有効である（PROFILE=&lt;profile&gt;） |
| `setup-organization-baseline-stack-instance-region-probe` | [所有者] 認可の実測: 使い捨ての role に apply-identity の role の stack instance の文の写しと対照を置き、存在しない OU を指す UpdateStackInstances が regions の通りごとに拒まれるかを確かめ、作ったものを消す（PROFILE=&lt;organization_admin の一時の profile&gt;） |
| `setup-organization-baseline-stack-instances-check` | 3.5 の昇格の後: break-glass の StackSet が在り、メンバーアカウントのそれぞれに CURRENT の stack instance が在る（PROFILE=&lt;profile&gt;） |
| `setup-organization-baseline-stacksets-access` | 3.5: StackSets の信頼アクセスを有効にする（PROFILE=&lt;profile&gt;） |
| `setup-organization-baseline-stacksets-access-check` | 3.5 の確認: StackSets の信頼アクセスと、その service-linked role が在る（PROFILE=&lt;profile&gt;） |
| `setup-security-tooling-access-analyzer-check` | 3.10: 使うリージョンのそれぞれで、組織の外部アクセスの analyzer が宣言の名前の1つだけで ACTIVE であることを、読み取りで確かめる（PROFILE=&lt;security の profile&gt;） |
| `setup-security-tooling-aggregator-check` | 3.4: Config の組織の aggregator の構成・source の状態・集まったデータの範囲を、読み取りで確かめる（PROFILE=&lt;security の profile&gt;） |
| `setup-security-tooling-alarm-notify` | 3.9: 使用の alarm を1つ ALARM にし、Slack に届くことを人が見て、OK に戻ったことを確かめる（PROFILE=&lt;security の break-glass の role の profile&gt;、種類を選ぶなら KIND=&lt;種類&gt;） |
| `setup-security-tooling-dlq-read` | 3.3: dead-letter queue の message を受け取り、失敗の理由と finding の ID を出す。消さない（PROFILE=&lt;読み手の permission set の profile&gt;） |
| `setup-security-tooling-export-check` | 3.6: 使うリージョンの GuardDuty の finding の書き出し先が、宛先の GuardDuty の受けの Bucket へ PUBLISHING であることを、読み取りで確かめる（PROFILE=&lt;security の profile&gt;） |
| `setup-security-tooling-macie-check` | 3.8: 使うリージョンのそれぞれで、Macie の session・組織の設定・メンバーの状態と、自動の機微データ検出が ENABLED かつ ALL であることを、読み取りで確かめる（PROFILE=&lt;security の profile&gt;） |
| `setup-security-tooling-macie-members` | 3.7: 使うリージョンで Macie のメンバーでない、共有の ID の一覧の security のほかのアカウントを、メンバーに足す（PROFILE=&lt;security の break-glass の role の profile&gt;、ORG_PROFILE=&lt;管理アカウントの profile&gt;） |
| `setup-security-tooling-notification-check` | 3.1: GuardDuty の finding の通知の rule・target・dead-letter queue・鍵・alarm の構成を、読み取りで確かめる（PROFILE=&lt;security の profile&gt;） |
| `setup-security-tooling-retired-regions-check` | 3.5: 使うリージョンの外に GuardDuty の detector と Security Hub が無いことを、読み取りで確かめる（PROFILE=&lt;security の profile&gt;） |
| `setup-security-tooling-retired-regions-disable` | 3.5: 使うリージョンの外の finding の無い GuardDuty の detector を消し、Security Hub を無効にする（PROFILE=&lt;security の break-glass の role の profile&gt;） |
| `setup-security-tooling-sample-findings` | 3.2: sample finding を1つ作り、Slack に届くことを人が見る（PROFILE=&lt;security の break-glass の role の profile&gt;） |
| `setup-service-handoff-check` | 受け側の3つの environment に、管理する secret（apply は6つ、ほかは5つ）がそろい、set の基準の時刻以後に更新されたことを確かめる（PROFILE=&lt;profile&gt; ENV=&lt;env&gt; REPO=&lt;owner&gt;/&lt;受け側のリポジトリ&gt; SINCE=&lt;set が出した基準の時刻&gt;） |
| `setup-service-handoff-set` | 払い出しの契約の parameter から、受け側の3つの environment に secret を置く（PROFILE=&lt;その env のアカウントの profile&gt; ENV=&lt;env&gt; REPO=&lt;owner&gt;/&lt;受け側のリポジトリ&gt;） |
| `setup-state-backend-output-key-retire` | 旧の出力の鍵9本の退役（break-glass）: 全 env の前提を読んでから、APPLY=1 のときだけ削除を予約し alias を消す。EVIDENCE の統括の記録は形と揃いだけを確かめ、記録が事実であることは確かめない（gh を起動しない）（PROFILES="&lt;env&gt;=&lt;break-glass の profile&gt; ..." READ_PROFILES="&lt;env&gt;=&lt;read-only の profile&gt; ..." EVIDENCE=&lt;記録の file&gt; [APPLY=1]） |
| `setup-state-backend-output-key-versions` | 旧の出力の鍵の版の照合（読むだけ）: 18の出力の Bucket の既定の鍵と全版の鍵を読み、旧の出力の鍵の版が無いことを判定する。REQUIRE_SWITCHED=1 なら払い出しの Bucket の既定の鍵が払い出しの state の鍵であること（予約の前）を求める（PROFILES="admin=&lt;read-only の profile&gt; security=... log-archive=... dev=... stg=... prd=..." [REQUIRE_SWITCHED=1]） |

<!-- END_MAKE_TARGETS setup/ -->

### 直下

リポジトリ直下の `Makefile`（`include` の並びと、一覧を出す `help`）と、`.makefiles/` 直下の `runner.mk`（起動の前置き）、
`versions.mk`（版の写しの反映と照合）、`host-tools.mk`（ホストへの道具の導入）。

`mise.lock` は `make mise-lock` で書き直す。手元の素の `mise install`（mise の自動の install を含む）は lock の全体を作り直し、
`disable_tools` の道具まで載せて `mise.lock` を書き換えることがある。書き換わった `mise.lock` は `make versions-check`
（pre-commit と CI）が commit の前に落とすので、`git restore mise.lock` で戻す。

`make mise-lock` は、ホストの `mise` が `mise.toml` の `min_version` の版だと確かめられなければ、`mise.lock` を書かずに
落ちる。手元の mise を入れ替えずに宣言の版で作るには、次のコマンドを走らせる。宣言の版の配布物を gitignore された `tmp/`
の下の、実行ごとの一時ディレクトリへ取り、`SHASUMS256.txt` のうち名前がその配布物とちょうど一致する1行の照合値で照らし、
通ったときだけ `PATH` の先頭に置いて `make mise-lock` を走らせ、終われば消す。`<版>` は `min_version`、`<OS>-<arch>` は
手元の配布物の名前（`macos-arm64`・`linux-x64` など）。
`sh -c` に包んでいるので、fish からも同じ形で走る。

```sh
sh -euc 'v=$1; a=mise-v$v-$2; mkdir -p tmp; d=$(mktemp -d "$PWD/tmp/mise-$v.XXXXXX"); trap "rm -rf \"\$d\"" EXIT
gh release download "v$v" --repo jdx/mise -p "$a" -p SHASUMS256.txt -D "$d"
h=$(awk -v a="$a" "\$2 == a || \$2 == \"./\" a { n++; h = \$1 } END { if (n != 1) exit 1; print h }" "$d/SHASUMS256.txt")
printf "%s  %s\n" "$h" "$d/$a" | shasum -a 256 -c -
mv "$d/$a" "$d/mise"
chmod +x "$d/mise"
PATH="$d:$PATH" make mise-lock' _ <版> <OS>-<arch>
```

<!-- BEGIN_MAKE_TARGETS . -->

| Target | Description |
| --- | --- |
| `aws-cli-signature-check` | mise.lock の AWS CLI の Linux の照合値を配布元の署名で照らす（BASE を渡すと、照合の入力が BASE と同じ変更では照らさない） |
| `mise-lock` | mise.toml の版から mise.lock を書き直す（上流の API を引くので手元で走らせる。AWS CLI の署名を照らせた lock だけを置く） |
| `pin-mise-check` | Dockerfile と setup-mise の mise 本体の版と照合値が宣言どおりか検証（書き換えなし・CI用） |
| `pin-mise-resolve` | mise.toml の min_version の mise 本体の版と配布物の sha256 を Dockerfile と setup-mise へ書く |
| `setup-host-tools-install` | ホストで実行する道具を mise.toml の版で導入 |
| `versions-apply` | mise.toml の版を Dockerfile / go.mod の写しへ反映 |
| `versions-check` | 写しと mise.lock が mise.toml 通りか検証（書き換えなし・CI用） |

<!-- END_MAKE_TARGETS . -->
