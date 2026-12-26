## 検査をどこで走らせるか。**検査の定義そのものはここに書かない。**
## 実行環境の差はこの前置きだけで表す（ADR-0503 決定8）。
##
##   RUNNER_MODE=container （既定）  mise.toml から組んだイメージで実行する
##   RUNNER_MODE=host              用意済みの道具を直接実行する
##
## CI は host で呼ぶ（ADR-0503 決定7）。道具の版はどちらの経路でも mise.toml が決める。

RUNNER_MODE ?= container

## npm 側の道具をホストで起動する前置き（ADR-0503 決定7・17）。lockfile を frozen で入れてから、
## 入れた先の道具を起動する。排他・install・起動は scripts/toolchain/node-tools の exec が持つ。
NODE_TOOLS_DIR := docker/tools/node
NODE_INSTALL_LOCK := tmp/node-tools-install.lock

## PyPI 側の道具をホストで起動する前置き（ADR-0503 決定7・17）。lockfile をハッシュ照合つきで venv へ同期してから、
## venv の道具を起動する。排他・同期・起動は scripts/toolchain/python-tools の exec が持つ。
PYTHON_TOOLS_IN := python/graphify.in
PYTHON_TOOLS_LOCK := python/pylock.graphify.toml
PYTHON_TOOLS_VENV := tmp/python-tools/venv
PYTHON_SYNC_LOCK := tmp/python-tools-sync.lock

ifeq ($(RUNNER_MODE),host)
GO_TOOL :=
SCRIPT_RUN_DIR = $(SCRIPT_BIN)
# host(toolchain/node-tools): lockfile — RUNNER_MODE=host では、lockfile を frozen で入れた npm 側の道具をホストで起動する（決定7・17）
NODE_TOOL = $(call RUN_SCRIPT_HOST_ARGS,toolchain/node-tools) exec -dir "$(CURDIR)/$(NODE_TOOLS_DIR)" -lock "$(CURDIR)/$(NODE_INSTALL_LOCK)"
# host(toolchain/python-tools): lockfile — RUNNER_MODE=host では、lockfile をハッシュ照合つきで同期した PyPI 側の道具をホストで起動する（決定7・15）
PY_TOOL = $(call RUN_SCRIPT_HOST_ARGS,toolchain/python-tools) exec -in "$(CURDIR)/$(PYTHON_TOOLS_IN)" -lockfile "$(CURDIR)/$(PYTHON_TOOLS_LOCK)" -venv "$(CURDIR)/$(PYTHON_TOOLS_VENV)" -lock "$(CURDIR)/$(PYTHON_SYNC_LOCK)"
else
# ホストの gh からトークンを借りる。未認証の GitHub API は 60 req/hour・IP 単位で、
# イメージの install 群を賄えず 403 になる。token は build の secret に限り、起動したコンテナの道具には見せない。
HOST_GITHUB_TOKEN = GITHUB_TOKEN="$${GITHUB_TOKEN:-$$(gh auth token 2>/dev/null || true)}"
# 生成物をホストの所有者で書き出すため uid/gid を渡す（root で書くと本人が消せない）。
# イメージは入力（Dockerfile と、それが写すファイル）のハッシュを名前に持つので、入力を変えれば別のイメージで走る。
# host(toolchain/compose-run): docker — ツールランナーのイメージが無ければ組み、その service で道具を起動する
COMPOSE_RUN = RUNNER_UID=$$(id -u) RUNNER_GID=$$(id -g) \
	RUNNER_GIT_COMMON_DIR="$$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null)" \
	$(HOST_GITHUB_TOKEN) \
	$(call RUN_SCRIPT_HOST_ARGS,toolchain/compose-run) run $(1)
GO_TOOL = $(call COMPOSE_RUN,go_tool_runner)
SCRIPT_RUN_DIR = $(SCRIPT_BIN)/runner
NODE_TOOL = $(call COMPOSE_RUN,node_tool_runner)
PY_TOOL = $(call COMPOSE_RUN,python_tool_runner)
endif

## 運用機構（scripts/）の起動。`go run` にせず、ビルドしてからリポジトリ直下で実行する（理由は .makefiles/README.md）。
## どの前置きも GOWORK=off を export する（ADR-0103 決定14）。RUN_SCRIPT 系ではビルドと、起動した道具が呼ぶ go に効く。
## BUILD_SCRIPT_HOST ではビルドにだけ効き、後で別に起動する道具の環境には届かない。
##
## 起動する前置きは、道具を tmp/bin の下の自分だけの一時ディレクトリ（.run.<道具>.tmp.XXXXXX、mktemp -d）へビルドし、
## Go の build ID で名付けたディレクトリ（.run.<道具>.<build ID>）へ移してから exec する。build ID のディレクトリの binary は
## 置いた後に書き換えないので、並行の起動が実行中の binary を置き換え合わない（コンテナの bind mount では、実行中の file の
## 上への rename が原子的でないことがある）。置くのは、mkdir で作れた空のディレクトリへの rename だけで、同じビルドを並行に
## 置こうとした相手は、置かれた binary を使う。まだ置かれていないとき、置けなかったとき、build ID を読めないときは、自分の
## 一時ディレクトリの binary を起動する。一時の名前に pid を使わないのは、コンテナが起動ごとに pid の名前空間を分け、並行の2つが
## 同じ pid を取りうるため。exec するので、PID・シグナル・標準入出力・継いだ fd は道具がそのまま受ける。使ったディレクトリは
## 使い回す前に touch -c で新しくし（消された後に空のファイルを作らない）、起動の直前に、これから起動するディレクトリを除いて、
## 60分使われていない同じ道具の .run.<道具>.* を消す
## （build ID は commit と作業ツリーの変更で変わるので、古いビルドを溜めない。実行中の binary を消しても、走っている道具は
## 止まらない。消すのは後始末なので、消せなくても起動を止めない）。ビルドが落ちたときは空の一時ディレクトリを消し、ビルドの終了コードで
## 終える。token を外す前置きは、go を走らせる所（ビルドと build ID の読み取り）で token とコマンドラインの変数を外し、unset が
## 落ちたら進まないよう && でつなぐ（|| の左の subshell には set -e が効かない）。
SCRIPT_BIN := tmp/bin
## RUN_SCRIPT の .run の置き場（SCRIPT_RUN_DIR）は、ツールランナーのコンテナでは tmp/bin/runner に分ける。ホストとコンテナの
## build ID は違うので、同じ置き場では互いのディレクトリを掃除し合い、使い回す直前のディレクトリを消しうる。
RUN_SCRIPT = $(GO_TOOL) sh -c 'set -eu; export GOWORK=off; mkdir -p $(SCRIPT_RUN_DIR); \
	d=$$(mktemp -d "$$PWD/$(SCRIPT_RUN_DIR)/.run.$(notdir $(1)).tmp.XXXXXX"); \
	(go -C scripts build -o "$$d/$(notdir $(1))" ./$(1)) || { rc=$$?; rmdir "$$d" || true; exit $$rc; }; \
	if id=$$( (go tool buildid "$$d/$(notdir $(1))")) && id=$$(printf "%s" "$$id" | sed "s|/|_|g") && [ -n "$$id" ]; then t="$$PWD/$(SCRIPT_RUN_DIR)/.run.$(notdir $(1)).$$id"; \
	if mkdir "$$t" 2>/dev/null; then if mv -f "$$d/$(notdir $(1))" "$$t/$(notdir $(1))"; then rmdir "$$d" || true; d="$$t"; fi; \
	elif touch -c "$$t" 2>/dev/null || true; [ -x "$$t/$(notdir $(1))" ]; then rm -rf "$$d" || true; d="$$t"; fi; fi; \
	find "$$PWD/$(SCRIPT_RUN_DIR)" -maxdepth 1 -type d -name ".run.$(notdir $(1)).*" ! -path "$$d" -mmin +60 -exec rm -rf {} + 2>/dev/null || true; \
	exec "$$d/$(notdir $(1))" $(2)'

## 道具をビルドだけする（起動しない）。同じ置き場の別の道具が、ビルドしたものを tmp/bin/<道具> から起動する。一時ディレクトリへ
## ビルドしてから mv で置き換える（rename は同じ FS の中で原子的で、並行のビルドが書きかけの binary を読まない）。置き換えに
## 失敗して残った一時ディレクトリは、起動する前置きの掃除が消す。$(2) は go build の追加の flag（-ldflags など。省ける）で、
## sh -c の本文に入るので、値は呼び出し元が環境変数で渡し、本文では $$<名前> で参照する。
BUILD_SCRIPT_HOST = sh -c 'set -eu; export GOWORK=off; mkdir -p $(SCRIPT_BIN); d=$$(mktemp -d "$$PWD/$(SCRIPT_BIN)/.run.$(notdir $(1)).tmp.XXXXXX"); \
	(go -C scripts build $(if $(2),$(2) )-o "$$d/$(notdir $(1))" ./$(1)) || { rc=$$?; rmdir "$$d" || true; exit $$rc; }; mv -f "$$d/$(notdir $(1))" "$$PWD/$(SCRIPT_BIN)/$(notdir $(1))"; rmdir "$$d" || true'

## 提供段のコンテナに無い前提を要する道具の起動。RUN_SCRIPT と同じく直下で実行する。
##
## どの前提に当たるかは、呼び出し元の .mk の入口の直上の印 `# host(<区分>/<道具>): <区分> — <理由>` が持つ（scripts/workflow/host-entry-lint）。
RUN_SCRIPT_HOST = sh -c 'set -eu; export GOWORK=off; mkdir -p $(SCRIPT_BIN); \
	d=$$(mktemp -d "$$PWD/$(SCRIPT_BIN)/.run.$(notdir $(1)).tmp.XXXXXX"); \
	(go -C scripts build -o "$$d/$(notdir $(1))" ./$(1)) || { rc=$$?; rmdir "$$d" || true; exit $$rc; }; \
	if id=$$( (go tool buildid "$$d/$(notdir $(1))")) && id=$$(printf "%s" "$$id" | sed "s|/|_|g") && [ -n "$$id" ]; then t="$$PWD/$(SCRIPT_BIN)/.run.$(notdir $(1)).$$id"; \
	if mkdir "$$t" 2>/dev/null; then if mv -f "$$d/$(notdir $(1))" "$$t/$(notdir $(1))"; then rmdir "$$d" || true; d="$$t"; fi; \
	elif touch -c "$$t" 2>/dev/null || true; [ -x "$$t/$(notdir $(1))" ]; then rm -rf "$$d" || true; d="$$t"; fi; fi; \
	find "$$PWD/$(SCRIPT_BIN)" -maxdepth 1 -type d -name ".run.$(notdir $(1)).*" ! -path "$$d" -mmin +60 -exec rm -rf {} + 2>/dev/null || true; \
	exec "$$d/$(notdir $(1))" $(2)'

## token は起動する道具にだけ渡す。build では、token とコマンドラインの変数を運ぶ MAKEFLAGS を外す。
## $(3) は道具が token を読む環境変数の名前（既定 GITHUB_TOKEN）。
RUN_SCRIPT_HOST_GITHUB = sh -c 'set -eu; export GOWORK=off; mkdir -p $(SCRIPT_BIN); \
	d=$$(mktemp -d "$$PWD/$(SCRIPT_BIN)/.run.$(notdir $(1)).tmp.XXXXXX"); \
	(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go -C scripts build -o "$$d/$(notdir $(1))" ./$(1)) || { rc=$$?; rmdir "$$d" || true; exit $$rc; }; \
	if id=$$( (unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go tool buildid "$$d/$(notdir $(1))")) && id=$$(printf "%s" "$$id" | sed "s|/|_|g") && [ -n "$$id" ]; then t="$$PWD/$(SCRIPT_BIN)/.run.$(notdir $(1)).$$id"; \
	if mkdir "$$t" 2>/dev/null; then if mv -f "$$d/$(notdir $(1))" "$$t/$(notdir $(1))"; then rmdir "$$d" || true; d="$$t"; fi; \
	elif touch -c "$$t" 2>/dev/null || true; [ -x "$$t/$(notdir $(1))" ]; then rm -rf "$$d" || true; d="$$t"; fi; fi; \
	find "$$PWD/$(SCRIPT_BIN)" -maxdepth 1 -type d -name ".run.$(notdir $(1)).*" ! -path "$$d" -mmin +60 -exec rm -rf {} + 2>/dev/null || true; \
	$(or $(3),GITHUB_TOKEN)="$${$(or $(3),GITHUB_TOKEN):-$$(gh auth token 2>/dev/null || true)}" exec "$$d/$(notdir $(1))" $(2)'

## RUN_SCRIPT_HOST_GITHUB の、前置きとして使う形。引数はすべて後ろに続けて渡す。$(2) は token の環境変数の名前。
RUN_SCRIPT_HOST_GITHUB_ARGS = sh -c 'set -eu; export GOWORK=off; mkdir -p $(SCRIPT_BIN); \
	d=$$(mktemp -d "$$PWD/$(SCRIPT_BIN)/.run.$(notdir $(1)).tmp.XXXXXX"); \
	(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go -C scripts build -o "$$d/$(notdir $(1))" ./$(1)) || { rc=$$?; rmdir "$$d" || true; exit $$rc; }; \
	if id=$$( (unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go tool buildid "$$d/$(notdir $(1))")) && id=$$(printf "%s" "$$id" | sed "s|/|_|g") && [ -n "$$id" ]; then t="$$PWD/$(SCRIPT_BIN)/.run.$(notdir $(1)).$$id"; \
	if mkdir "$$t" 2>/dev/null; then if mv -f "$$d/$(notdir $(1))" "$$t/$(notdir $(1))"; then rmdir "$$d" || true; d="$$t"; fi; \
	elif touch -c "$$t" 2>/dev/null || true; [ -x "$$t/$(notdir $(1))" ]; then rm -rf "$$d" || true; d="$$t"; fi; fi; \
	find "$$PWD/$(SCRIPT_BIN)" -maxdepth 1 -type d -name ".run.$(notdir $(1)).*" ! -path "$$d" -mmin +60 -exec rm -rf {} + 2>/dev/null || true; \
	$(or $(2),GITHUB_TOKEN)="$${$(or $(2),GITHUB_TOKEN):-$$(gh auth token 2>/dev/null || true)}" exec "$$d/$(notdir $(1))" "$$@"' $(notdir $(1))

## RUN_SCRIPT_HOST の、前置きとして使う形。引数はすべて後ろに続けて渡す（sh -c の本文に埋めない）。build では token と
## MAKEFLAGS を外す（起動した道具には残る）。
RUN_SCRIPT_HOST_ARGS = sh -c 'set -eu; export GOWORK=off; mkdir -p $(SCRIPT_BIN); \
	d=$$(mktemp -d "$$PWD/$(SCRIPT_BIN)/.run.$(notdir $(1)).tmp.XXXXXX"); \
	(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go -C scripts build -o "$$d/$(notdir $(1))" ./$(1)) || { rc=$$?; rmdir "$$d" || true; exit $$rc; }; \
	if id=$$( (unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go tool buildid "$$d/$(notdir $(1))")) && id=$$(printf "%s" "$$id" | sed "s|/|_|g") && [ -n "$$id" ]; then t="$$PWD/$(SCRIPT_BIN)/.run.$(notdir $(1)).$$id"; \
	if mkdir "$$t" 2>/dev/null; then if mv -f "$$d/$(notdir $(1))" "$$t/$(notdir $(1))"; then rmdir "$$d" || true; d="$$t"; fi; \
	elif touch -c "$$t" 2>/dev/null || true; [ -x "$$t/$(notdir $(1))" ]; then rm -rf "$$d" || true; d="$$t"; fi; fi; \
	find "$$PWD/$(SCRIPT_BIN)" -maxdepth 1 -type d -name ".run.$(notdir $(1)).*" ! -path "$$d" -mmin +60 -exec rm -rf {} + 2>/dev/null || true; \
	exec "$$d/$(notdir $(1))" "$$@"' $(notdir $(1))

## literal_value は、変数 $(1) の値を返す。コマンドラインと環境から来た値は make に展開させず字面のまま返す
## （ref の名前は $ を含みうる）。Makefile の中の既定は展開する。
literal_value = $(if $(filter command environment,$(firstword $(origin $(1)))),$(value $(1)),$($(1)))

.PHONY: tool-image-prune ## 14日使われていないツールランナーの共有のイメージを消す（使用中のものと、起動の記録が無いものは残す）

# host(toolchain/compose-run): docker — ホストの docker が持つイメージを消す
tool-image-prune:
	@$(call RUN_SCRIPT_HOST,toolchain/compose-run,prune)
