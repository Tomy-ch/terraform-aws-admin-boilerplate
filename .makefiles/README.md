# .makefiles

## Role

Definitions of `make` targets. The `Makefile` at the repository root assembles them by `include`-ing the `.mk` files here.

make holds only the **order** in which it invokes the operations substrate (`scripts/`) and tools, and light conditional branching. Judgment, computation,
iteration, and processing scripts belong to the operations substrate's Go, and so do the tests
([0702](../docs/adr/0702-repository-operations-substrate.md) decisions 24 and 25).
What each tool checks is owned by [`scripts/README.md`](../scripts/README.md). This document owns only their invocation.

**Do not write the target list by hand.** The canonical list is the `Makefile` and, in the files reached from it through `include`, the
`.PHONY: <name> ## <description>` declarations. The tables in the per-area sections are what `make makefiles-readme-apply` writes from those declarations as
generated regions, and `make help` prints its list from the same declarations ([0701](../docs/adr/0701-documentation-ownership-and-language.md) decisions 2 and 4).
Do not edit inside a region by hand; fix the declaration and regenerate. `make makefiles-readme-check` fails on drift between a region and the declarations.
The prose outside the tables holds only what the declarations cannot express.

## Naming conventions

Conventions (no check enforces them; review of the Pull Request that adds a `.mk` looks at them):

- **A recipe only calls tools in order and does light conditional branching.** Do not write processing scripts or tests in a `.mk`.
  Once a recipe holds processing, replace that mechanism wholesale with the operations substrate's Go (0702 decision 25).
- **Do not make a canary a make target either.** That a check fails on input it must fail on is confirmed by the check's Go, in the same invocation, before the main scan
  (0702 decision 25).
- **When you add a `.mk`, add an `include` for it in the same change, to the `Makefile` or to the `.mk` that uses it.** If nothing
  `include`s a `.mk`, that `.mk` defines nothing.
- Declare a target that appears in the list with the single line `.PHONY: <name> ## <description>`. A line not in this form appears neither in `make help`
  nor in the per-area section tables ("Notes" below).
- **When you add a target, run `make makefiles-readme-apply` and `make agent-rules-apply` in the same change.**
  When you add a new directory under `.makefiles/`, place a `###` section and the generated-region markers for it in the per-area sections of both this file
  and the translation `README.ja.md`. apply writes only inside regions; it does not add sections or markers, and it writes neither file while
  either one lacks the region.
- Pair a target that writes a declaration into various places with the target that fails on their drift, as `-apply` and `-check`
  (0702 decisions 10 and 11).
- **Do not give a target a name starting with `ai-`.** It is reserved for the `make ai-<target>` entry point ("Notes" below).
  `scripts/agent/agent-rules` treats declarations and rules with such names as errors

## Notes

### Conditions for appearing in the list

`make help` and the per-area section tables collect, from the files reached from the `Makefile` through `include`, lines of the form `.PHONY: <name> ## <description>`
and nothing else. The parsing is owned by `scripts/lib/makedecl`, and `scripts/lint/makefiles-readme` (tables and `help`) and
`scripts/agent/agent-rules` use the same parsing.

- A `.PHONY` without `## <description>` works as a target but does not appear in the list (`help` itself is one)
- A block of `##` lines **directly following** a `.PHONY` is not read. That is prose for readers
- A `.PHONY` line that has `##` but a different form, a second declaration of the same name, and a `.mk` that is not `include`d
  are not silently dropped from the list; they stop `make help`, apply, and check with an error

So the answer to "does this target exist" is not to search the `.mk` files but to run `make help` or read the per-area section
tables. The tables are split into sections by the directory, relative to `.makefiles/`, of the declaring file (the repository root
`Makefile` and files directly under `.makefiles/` go in the "Repository root" section).

### Check invocation

Define a check in one place, and express differences in the execution environment only through the invocation prefix ([0503](../docs/adr/0503-tool-execution-form.md) decisions 8-9).
`runner.mk` assembles the prefix, and `RUNNER_MODE` (default `container`, `host` in CI) switches it.

| Form | What it invokes | When to use |
| --- | --- | --- |
| `$(GO_TOOL)` | The Go-side tool runner | Off-the-shelf Go tools pinned by `mise.toml` (golangci-lint, trivy, hadolint, and others) |
| `$(NODE_TOOL)` | The npm-side tool runner. On host, it installs the lockfile of `docker/tools/node` frozen and then invokes the installed tool (`exec` of `scripts/toolchain/node-tools`) | markdownlint-cli2, commitlint |
| `$(PY_TOOL)` | The PyPI-side tool runner. On host, it checks `python/pylock.graphify.toml` as a declaration-and-lockfile pair, syncs it into a venv with hash verification, and then invokes the venv's tool (`exec` of `scripts/toolchain/python-tools`) | graphify |
| `$(call RUN_SCRIPT,<name>,<args>)` | Builds and invokes `scripts/<name>` | Checks this repository wrote |
| `$(call RUN_SCRIPT_HOST,<name>,<args>)` | Same as above, but without going through the container | Entry points that fall under the host rows of ADR-0503 decision 4 (those that invoke `aws` with live credentials, those that need prerequisites the tool runner's provisioning stage lacks, and lockfile generation and verification). The category of each entry point is held by the marker `# host(<category>/<tool>): <category> — <reason>` directly above the entry point's declaration (vocabulary and how it is checked: `scripts/workflow/host-entry-lint`, `make host-entry-lint`). Examples: rewriting the copy of the mise binary in the image (the container path builds the image before invocation, and fails there if the copied mise is below the lower bound in mise.toml); calling `docker` (tools that upstream distributes as images — Checkov / KICS / Semgrep CE — are invoked by `scripts/terraform/iac-scan` without mounting; ADR-0503 decisions 4 and 7); fixing or checking an image build's input (the copy) (without assuming that image can be built); invoking a child make (the child make picks the prefix per check and invokes the host's terraform or docker; `scripts/release/check-set`); calling the GitHub API (via `RUN_SCRIPT_HOST_GITHUB`, which passes the token only to the invoked tool, not to the build); entry points that only read a list (`make help`; it is the `Makefile`'s default goal, so `make` with no arguments is the same) |
| No prefix (`terraform` directly) | The host's terraform | Terraform-side checks (ADR-0503 decisions 4 and 5). Only TFLint goes through `$(GO_TOOL)` |

The reason the last one is needed differs by caller, and each reduces to "a prerequisite the tool runner cannot provide"
— the image is built so that no version manager remains in the provisioning stage ([0503](../docs/adr/0503-tool-execution-form.md) decision 11),
the tool runner cannot be built if the image's mise binary is below the lower bound, the tool runner has no `docker`, a child make invokes host tools, `git` / `gh` / the GitHub API use the host's credentials, an entry point that only reads a list must not require docker. **Which one applies is held by
the comment in the calling `.mk`.**

**This table covers every check invocation. Operations do not belong here** — see `github/operation/` and
`terraform/operation/` in the per-area sections.

`RUN_SCRIPT` builds before invoking because `scripts/` is a module root and `go -C scripts run` moves the
working directory there, while each tool resolves paths relative to the repository root.

### Quiet entry points for agents

`make ai-<target>` runs `<target>` in a child make and writes standard output and standard error together to `tmp/ai-logs/<target>.txt`,
overwriting it (the entry point is `agents/quiet.mk`; judgment, the log, and exit-code handling are in `scripts/agent/ai-quiet`). On success it prints
nothing and exits 0. On failure it prints one line with the log location and the child make's exit code, and exits with the same exit code. The
`make: *** [ai-<target>] Error N` that the outer make prints stays as is.

- **The text is not altered.** Color control characters and count lines remain in the log. Success or failure is decided only by the child make's exit code
- **The log is kept on success too.** Silence is not evidence that there are no findings, so when reporting a check's findings or counts,
  read the full log
- **It is a prefix because a `%-ai` suffix would split matches with existing pattern rules, and the losing side would silently do something else**.
  The prefix lives in one place, `override AI_QUIET_PREFIX` in `agents/quiet.mk`, and `scripts/agent/agent-rules` and `scripts/lint/skill-lint` also
  read it from there (it is override because replacing it on the command line would take the entry-point spelling out of the Codex rules)
- **Targets whose output itself is read are not wrapped** — those whose output is a value or an artifact, and those that only report and return 0. Add
  them from that target's `.mk` with `override AI_QUIET_EXCLUDE += <make filter pattern>` (it is override so that
  a command-line assignment does not erase the list; `scripts/lint/skill-lint` fails other forms); calling one with `ai-` fails and shows the plain invocation. Find the current list with
  `rg -n AI_QUIET_EXCLUDE Makefile .makefiles`
- A name that cannot be run quietly (containing `/`, `=`, or whitespace, stacking `ai-`, and so on) fails without starting a child
- **Running the same target concurrently in the same worktree makes the later one fail as "running"** (a lock per
  target, kept in `tmp/ai-locks`, which `clean-ai-logs` does not delete). **Do not list several `ai-` targets with `-j`** — each target starts its own child make, so shared prerequisites
  (such as `tf-init`) run again in each child. To run several, list them with plain make
- Called with `make -n`, `-q`, or `-t`, it prints the child's output directly instead of routing it to the log (the entry point's tool is still built)
- If the log is a symlink, it fails without following it. When the child ends by a signal, it uses an exit code of 128 plus the signal number
  and prints the failure line
- The child's standard input is empty, so a target that asks for input fails instead of stopping at a prompt
- CI and `.lefthook.yaml` call the plain targets. No check detects it if that stops being true
- The Codex rules also forbid the `ai-` spelling of a forbidden target (`scripts/agent/agent-rules`)

### Relation to local hooks

`.lefthook.yaml` only calls `make <target>` and defines no checks. Authority lies with CI; the hooks
exist for fast feedback ([0501](../docs/adr/0501-development-tooling-composition.md) decision 26).
**Do not create a check that holds only in a hook** ([0702](../docs/adr/0702-repository-operations-substrate.md) decision 19).

Heavy pre-commit checks are called through `gate-<name>` in `hygiene/load-band.mk`. Only when the host is saturated and the PR's
CI will run that check for the change being committed, it skips running locally and prints that it delegated. The details of the judgment are in `scripts/README.md`'s
load-band row. CI does not call `gate-*`; it calls the original entry points.

## Per-area sections

### `agents/`

Entry points that support agents' work — `ai-<target>`, which runs a target quietly ("Notes"), the entry point that hands a sync-ai port contract to
Codex, generation and verification of the Codex rules and Claude Code settings for operations that agents must not run or must confirm before running,
and the build of the Claude Code hook binary. What lives where is owned by `.codex/README.md` and `.claude/README.md`; the classification and the row table by
`scripts/lib/agentrules`.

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

Dockerfile and compose checks, and image digest pinning.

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

Checks for workflows and actions, commit messages, the egress SSOT, pinning of actions and runners, and resolution of the base branch. The judgment of the commit message range is owned by `scripts/release/commit-range`.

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

Operations on release branches, release tags, and repository initialization, operations on the revert branch that rolls back a failed apply, and reading the plan counts of a Pull Request (`pr-plan`; the judgment is owned by `scripts/release/pr-plan`).
Because these perform irreversible operations with the host's credentials, `RELEASE_TOOL` / `REPO_SETUP` are invoked with `RUN_SCRIPT_HOST`
and do not go through `RUNNER_MODE`. The reasons are in each `.mk`'s comments.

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

Applying branch protection, labels, and repository settings, the entry points for judging the Pull Request gate and line verification (`ci-changes`, `ci-gate-poll`,
`ci-line-poll`), and the entry point for judging that all needs succeeded (`ci-needs-judge`).
The protection-settings judgment and writes to GitHub are owned by `scripts/repo/repo-settings`; the gate, line verification, and needs judgments by `scripts/release/ci-gate`.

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

Formatting, lint, and tests for the Go of the operations substrate (`scripts/`). The judgment and canary of the formatting check are owned by `scripts/lint/gofmt-gate`.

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

Spelling, conformance to `.editorconfig`, the form of editorconfig-checker disable markers, and executables that slipped into commits. The judgments and canaries are owned by `scripts/lint/typos-gate`, `scripts/lint/editorconfig-gate`, `scripts/lint/editorconfig-directive-lint`, and `scripts/release/commit-range`.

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

Markdown style, ADR structure, existence of skill references, and this document's generated regions (the judgment is owned by `scripts/lint/makefiles-readme`).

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

Lockfile generation and verification for PyPI-side tools, and the knowledge graph ([0503](../docs/adr/0503-tool-execution-form.md) decisions 14-18). `graphify-update`, `graphify-query`, `graphify-fetch`, `graphify-source-branch`, and `graphify-publish` are not placed on the required-check path.

The knowledge graph of the public branches (the deployment branch of `branches.json`'s release_base, and each line) is published by `graphify.yaml` on every push
as an artifact (retained for 90 days). Running `make graphify-fetch` in a working worktree uses `GRAPHIFY_BRANCH` if set;
otherwise it searches for a public branch in the order working branch → the base chain of open Pull Requests in the same repository → the `origin` upstream at the stage with no PR,
and fetches the shared graph of the newest successful run that still holds an artifact into `tmp/graphify/shared/<artifact ID>/`, printing the runs it skipped. On a detached HEAD, multiple PRs, a cycle, or
failure to reach a public branch, it does not guess and asks for `GRAPHIFY_BRANCH=<public-branch>`. `make graphify-source-branch` prints only the branch chosen this way. Check the branch on the output's "取得元" (source) line against the working
base (the Pull Request's base), and read on the "鮮度" (freshness) line how the "生成元の commit" (generated-from commit) relates to your `HEAD` (`一致` same, `古い` behind, `先行` ahead, `分岐` diverged, `不明` unknown), then ask with the
`make graphify-query GRAPH=<fetched graph.json> Q='問い'` that the output shows. Fetching uses the user's `gh` authentication. A fine-grained
token needs Actions read permission.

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

Secret scanning, vulnerability and configuration scanning, and the supply-chain cooldown.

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

Terraform-side checks (fmt / validate / TFLint / `terraform test` / Policy Test, detection of in-infrastructure code,
agreement between the bootstrap plan's expected values and the identity root), and checks of those checks themselves. Policy Test's opa and conftest go through
`$(GO_TOOL)`.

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

Entry points that run Terraform. `local.mk` is for a person's local machine (logging in to AWS, init and plan of env roots); `ci.mk` is for
CI (plan and apply after assuming a role through OIDC). `ops-local.mk` is the local path of ops-migrate (ADR-0606 decision 19):
the owner runs the AWS CLI's `sts assume-role` with the profile of the break-glass IAM user to create a credentials file, and
`scripts/aws/ops-migrate` reads only that file.

It lies outside the check-invocation table and invokes the host's terraform and AWS CLI with the credentials of a person or of a CI role.
It does not go through `TF_ENV` (which strips credentials). The init and plan of `local.mk` invoke, in order, the stages of `scripts/aws/tf-local`
(`local-prepare` computes init values with aws, and `local-init` and `local-plan` invoke terraform).
The `ci.mk` entry points for credentials, plan, apply, lock release, and lock holding likewise invoke the stages of `scripts/aws/tf-local` (`ci-*`)
in order. The stages invoke aws, terraform, and conftest; make holds only the order of the stages. Only `ci-plan-admin-identity`, after the Policy stage,
builds `scripts/aws/bootstrap-check`, and the stage `ci-permissions` invokes it to evaluate the policy documents of the plan CI role
with `bootstrap-check plan-permissions`. Whether the stage is needed is decided not by make but by `tf-local ci-prepare` from the entry point's values
(plan, admin, identity), and if the stage does not run, `ci-finish` fails. For a plan of a promotion to the management account,
the stage `ci-live-permissions` first checks out the tree of the version of the preceding apply named by the serializing promotion-lock, plans that tree's
identity root, and applies every row of the table to the actual body of the CI role with that tree's evaluator. Whether it is a promotion
`tf-local ci-prepare` decides by whether the Pull Request's base (`GITHUB_BASE_REF`) is the management account's deployment branch (per the branch declaration); for a promotion it requires the `CI_LOCK_*`
promotion-lock values and confirms that the version equals the Pull Request's base (`CI_PR_BASE_SHA`). For a version from before the evaluator was introduced, whose tree has no
evaluator, it first confirms with `bootstrap-check live-drift` of the Pull Request's tree that the version's plan has no CI changes,
and evaluates with that version's `plan-permissions`. Only when this stage passes in a normal promotion (mode `normal`) does the stage `ci-permissions` allow deferring policies whose body
is undetermined. A recovery promotion (mode `recovery`) only checks the promotion-lock, is exempt from evaluating the preceding version,
and does not allow deferral. The identity root plan entry points
(`ci-plan-<env>-identity`) and apply entry points (`ci-apply-<env>-identity`)
then invoke the stage `ci-bootstrap-close` to judge the order of closing the bootstrap. Whether the stage is needed is likewise decided by `tf-local ci-prepare`
from the entry point's values (plan or apply, env, identity), and an apply entry point applies only a plan that passed that stage. The member identity root plan entry points
then invoke the stage `ci-bootstrap-close-vpc`, which, only when a `removed` block that releases that env exists, reads, for the set (`modules/default-regions`),
the default VPC of each region. Whether the stage is needed is decided by the number of `removed` blocks that `ci-bootstrap-close` counted, and if the stage does not run, `ci-finish` fails. Stages added after Policy are given by the entry point's target
in `CI_AFTER_POLICY` as a list of macro names. `ci-apply-admin-identity` invokes the stage `ci-applied-permissions` after apply, which checks the actual body and attachments of the control policies
against the applied structure with `bootstrap-check applied-permissions`. Whether the stage is needed is decided by `tf-local ci-prepare` from the entry point's values (apply, admin,
identity), and if the stage does not run, `ci-finish` fails. Since apply has already happened, the failure kind is written as `applied` (no revert).
Stages added after apply are given by the entry point's target in `CI_AFTER_APPLY` as a list of macro names.

`bootstrap-check-plan` reads a saved plan with `terraform show -json`, passes it to `scripts/aws/bootstrap-check` on standard input,
and compares it with the expected values of stages 2-4. Because the plan path and standard input are the host's, it is invoked with `RUN_SCRIPT_HOST`,
and `terraform show` is invoked with `env -i` so that credentials are not passed. `PARTIAL` can be passed only as a make argument.
`setup-bootstrap-check-account`, like `setup-aws-login`, strips the variables of `tf-local env-unset`, and with the bootstrap profile and
the identity root's region invokes `scripts/aws/bootstrap-check account`, passing the tree root `TF_BASE` as `-tf-base`. The bootstrap profile is
`TF_BOOTSTRAP_PROFILE`, used by the entry points meaningful only for stages 1-4 (`setup-aws-login`, `setup-bootstrap-admin-identity-init`, `setup-bootstrap-admin-identity-plan`,
`setup-bootstrap-check-account`, `setup/bootstrap.mk`). The profile of entry points that invoke Terraform (`TF_LOCAL_PROFILE`) has no common default.
`setup-bootstrap-admin-identity-init` and `setup-bootstrap-admin-identity-plan` use `TF_BOOTSTRAP_PROFILE` as the default, and each CI entry point sets a profile with the same name as its role
(that one line is checked by `scripts/lib/cientry`). Invoking these two entry points with `TF_LOCAL_PROFILE` empty makes `tf-local` reject the empty `-profile`. Entry points that span stages (`setup-bootstrap-verify`, `ci-trail`, `setup-sso-login`)
have no default profile and pass `PROFILE` literally. If it is empty, the operations substrate fails without invoking aws (ADR-0702 decision 26).
`setup-bootstrap-verify` invokes `scripts/aws/bootstrap-check verify`, passing `STAGE` and, when non-empty, `BOOTSTRAP_EXECUTOR` and `POLICY_SOURCE`. When `POLICY_SOURCE=reference`, it also passes the output location of `make tf-policy` (`-out`) as `-reference-dir`.
bootstrap-check owns invoking aws.
`check-plan-expected` compares the mock plan of run `check_plan` in `env/admin/identity` with `check-plan.expected` plus whichever `check-plan-*.expected` (conditional expected values) exist, using `scripts/aws/bootstrap-check plan -mock`.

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

Entry points for the checks and steps that a person performs in the runbooks. Each runbook has one `.mk`, and entry point names are
`setup-<runbook>-<step>`, plus the read-only `-check`. Like `setup-bootstrap-check-account` in `local.mk`, they
strip the variables of `tf-local env-unset` and, with `PROFILE` (for `bootstrap.mk`, the bootstrap profile) and the identity root's region,
invoke `scripts/aws/setup`. `ops-notification.mk`, `dns-zone.mk`, `account-baseline.mk`, and `finops.mk` are steps performed in each account; their region is the provider region of the `ENV`
workload root (`env/<ENV>`) (except the two default-VPC entry points of `account-baseline.mk`, which use the identity root that exists during bootstrap (`env/<ENV>/identity`)), and they also pass `ENV` as `-env`. `finops.mk` passes to `-usecase` `usecases/ops-notification`, which holds the name of the Topic used to verify the account. `audit-evidence.mk` covers read-only checks of log-archive's vault and the Config receiving Bucket, and creating the job that carries versions whose replication failed;
it sets region and the check's `-usecase` to log-archive's workload root (`env/log-archive`), and sets `PROFILE` per entry point to the log-archive or the management account profile.
`ops-ledger.mk` covers read-only checks of log-archive's ledger key and Bucket, and the step that places those values into secrets of the ops environments (`env-secrets`); it sets region and `-usecase` to `env/log-archive`, as `audit-evidence.mk` does, takes the log-archive profile in `PROFILE`, and `env-secrets` additionally takes `ENVIRONMENTS`, `REPO`, and the optional `REPLACE`.
Values a person passes (organization-baseline's `PROFILE`, `ORG_PROFILE`, `DENY_PROFILES`, `MEMBER_ENV`, `OU`, `REPORT_ID`, `IDC_USER`, `ENVIRONMENTS`, `REPO`; bootstrap's `ENVIRONMENTS`, `REPO`;
ops-notification's, account-baseline's, and finops's `PROFILE`, `ENV`; dns-zone's `PROFILE`, `ENV`, `ZONE`; audit-evidence's `PROFILE`, `SINCE`; ops-ledger's `PROFILE`, `ENVIRONMENTS`, `REPO`) are not embedded in the recipe body;
they are passed literally as environment variables via `literal_value`.
`security-tooling.mk` covers steps performed in the security account; it fixes region and `-usecase` to security's workload root (`env/security`) and `usecases/security-tooling`, and takes `PROFILE` (`notification-check` takes a profile that can read security, `sample-findings` and `alarm-notify` take the profile of security's break-glass role, and `dlq-read` takes the profile of the reader permission set). `macie-members` additionally takes the management account's `ORG_PROFILE`, and `alarm-notify` the optional `KIND`.
`service-handoff.mk` is the handover to the service platform repository; it takes in `PROFILE` the profile of the account of an env that has the handover, plus `ENV` and the receiving `REPO`, and uses as region the provider region of `ENV`'s identity root (`env/<ENV>/identity`). `-check` additionally takes `SINCE` (the reference time that set printed) and passes it literally even when empty (the judgments of emptiness and format are owned by `scripts/aws/setup`). `PROFILE`, `ENV`, `REPO`, and `SINCE` are passed via `literal_value`.
`ec2-report`, `-check`, and `-cancel` of 3.15 take the profile of the management account's account status report role (`<project>-ec2-report`).
`ec2-report` and `-check` take exactly one of `MEMBER_ENV` or `OU`, and `-check` additionally takes in `REPORT_ID` the ReportId that `ec2-report` printed.
`ec2-impact` of step 3 of 3.15 takes, in `PROFILE`, the profile of the read-only permission set of the `MEMBER_ENV` member account; in `ORG_PROFILE`, the profile of the management account's read-only permission set, which looks up the credentials' account ID from the organization; and `MEMBER_ENV`.
`ec2-defaults-check` of step 5 of 3.15 takes the same `PROFILE`, `ORG_PROFILE`, and `MEMBER_ENV` as `ec2-impact`, and does not take `IDS`.
`output-read-check` of step 9 of 3.12 takes, in `PROFILE`, a temporary profile of the `terraform-plan` permission set of the `MEMBER_ENV` account, and in the comma-separated `DENY_PROFILES`, the profiles that must be confirmed unable to read the full text, and uses as region the provider region of `MEMBER_ENV`'s identity root (`env/<MEMBER_ENV>/identity`).
`IDS` and `REPLACE` take effect only when `1`. Pre-write checks, diffs, confirmation input, and invoking aws and gh are owned by `scripts/aws/setup`
(0702 decisions 26 and 27). Because they read input from the terminal, they are invoked on the host.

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

### Repository root

The `Makefile` at the repository root (the `include` sequence and `help`, which prints the list), and, directly under `.makefiles/`, `runner.mk` (the invocation prefix),
`versions.mk` (propagation and verification of version copies), and `host-tools.mk` (installing tools on the host).

Rewrite `mise.lock` with `make mise-lock`. A plain local `mise install` (including mise's automatic install) rebuilds the whole lock,
and may rewrite `mise.lock` to include even the `disable_tools` tools. `make versions-check`
(pre-commit and CI) fails a rewritten `mise.lock` before commit, so restore it with `git restore mise.lock`.

If `make mise-lock` cannot confirm that the host's `mise` is the `min_version` version in `mise.toml`, it does not write `mise.lock` and
fails. To build with the declared version without replacing your local mise, run the following command. It fetches the declared version's artifact, under the gitignored `tmp/`,
into a per-run temporary directory, checks it against the checksum on the one line of `SHASUMS256.txt` whose name exactly matches that artifact,
and only when it passes puts it at the front of `PATH`, runs `make mise-lock`, and deletes it at the end. `<版>` is `min_version`, and `<OS>-<arch>` is
the name of your local artifact (`macos-arm64`, `linux-x64`, and so on).
It is wrapped in `sh -c`, so it runs in the same form from fish too.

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
