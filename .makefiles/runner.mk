## 検査をどこで走らせるか。**検査の定義そのものはここに書かない。**
## 実行環境の差はこの前置きだけで表す（ADR-0503 決定8）。
##
##   RUNNER_MODE=container （既定）  mise.toml から組んだイメージで実行する
##   RUNNER_MODE=host              用意済みの道具を直接実行する
##
## CI は host で呼ぶ（ADR-0503 決定7）。道具の版はどちらの経路でも mise.toml が決める。

RUNNER_MODE ?= container

## npm 側の道具をホストで起動する前置き（ADR-0503 決定7・17）。lockfile を frozen で入れてから、
## 入れた先の道具を起動する。排他・install・起動は scripts/node-tools の exec が持つ。
NODE_TOOLS_DIR := docker/tools/node
NODE_INSTALL_LOCK := tmp/node-tools-install.lock

## PyPI 側の道具をホストで起動する前置き（ADR-0503 決定7・17）。lockfile をハッシュ照合つきで venv へ同期してから、
## venv の道具を起動する。排他・同期・起動は scripts/python-tools の exec が持つ。
PYTHON_TOOLS_IN := python/graphify.in
PYTHON_TOOLS_LOCK := python/pylock.graphify.toml
PYTHON_TOOLS_VENV := tmp/python-tools/venv
PYTHON_SYNC_LOCK := tmp/python-tools-sync.lock

ifeq ($(RUNNER_MODE),host)
GO_TOOL :=
NODE_TOOL = $(call RUN_SCRIPT_HOST_ARGS,node-tools) exec -dir "$(CURDIR)/$(NODE_TOOLS_DIR)" -lock "$(CURDIR)/$(NODE_INSTALL_LOCK)"
PY_TOOL = $(call RUN_SCRIPT_HOST_ARGS,python-tools) exec -in "$(CURDIR)/$(PYTHON_TOOLS_IN)" -lockfile "$(CURDIR)/$(PYTHON_TOOLS_LOCK)" -venv "$(CURDIR)/$(PYTHON_TOOLS_VENV)" -lock "$(CURDIR)/$(PYTHON_SYNC_LOCK)"
else
# ホストの gh からトークンを借りる。未認証の GitHub API は 60 req/hour・IP 単位で、
# イメージの install 群を賄えず 403 になる。token は build の secret に限り、起動したコンテナの道具には見せない。
HOST_GITHUB_TOKEN = GITHUB_TOKEN="$${GITHUB_TOKEN:-$$(gh auth token 2>/dev/null || true)}"
# 生成物をホストの所有者で書き出すため uid/gid を渡す（root で書くと本人が消せない）。
# 起動の前にイメージを組み直す。run はイメージが在ると組み直さないので、Dockerfile か mise.toml を変えた後も
# 前のイメージで走り、前のイメージに無い置き場へ名前付きの volume を付けると、volume は root の 755 で作られて書けない。
# 組み直しの出力は、落ちたときだけ見せる（--quiet-build は落ちた段の出力も消す）。
COMPOSE_RUN = RUNNER_UID=$$(id -u) RUNNER_GID=$$(id -g) \
	RUNNER_GIT_COMMON_DIR="$$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null)" \
	$(HOST_GITHUB_TOKEN) \
	sh -c 'out=$$(docker compose build --progress=plain "$$1" 2>&1) || { rc=$$?; printf "%s\n" "$$out" >&2; exit $$rc; }; \
		exec docker compose run --rm -T "$$@"' compose-run $(1)
GO_TOOL := $(call COMPOSE_RUN,go_tool_runner)
NODE_TOOL := $(call COMPOSE_RUN,node_tool_runner)
PY_TOOL := $(call COMPOSE_RUN,python_tool_runner)
endif

## 運用機構（scripts/）の起動。`go run` にせず、ビルドしてからリポジトリ直下で実行する（理由は .makefiles/README.md）。
## どの前置きも GOWORK=off を export する（ADR-0103 決定14）。RUN_SCRIPT 系ではビルドと、起動した道具が呼ぶ go に効く。
## BUILD_SCRIPT_HOST ではビルドにだけ効き、後で別に起動する道具の環境には届かない。
##
## 起動する前置きは、tmp/bin の下に mktemp -d で作った自分だけの一時ディレクトリ（.run.<道具>.XXXXXX）へビルドし、その
## binary を起動して終わりを待ち、一時ディレクトリを消してから道具の終了コードで終える。並行の起動が同じパスを置き換え合わない
## ので、相手の書きかけや置き換えの途中の binary を起動しない（コンテナの bind mount では、実行中の file の上への rename が
## 原子的でないことがある）。一時の名前に pid を使わないのは、コンテナが起動ごとに pid の名前空間を分け、並行の2つが同じ pid を
## 取りうるため。exec しないので、前置きに届いた TERM・INT・HUP は道具へ TERM として送り、道具の終わりを待つ（標準入力は fd 3 に
## 写して渡す。非対話の sh は、後ろで走らせるコマンドの標準入力を /dev/null にし、dash は <&0 でも戻さない）。中断で残った一時ディレクトリは、同じ道具の
## 次の起動が、1日より古い .run.<道具>.* だけを消す（消すのは後始末なので、消せなくても起動を止めない）。ビルドが落ちたときは
## 空の一時ディレクトリを消し、ビルドの終了コードで終える。掃除と後始末は、どの前置きでも token とコマンドラインの変数を外した
## subshell で行う。token を外す前置きのビルドは、unset が落ちたら進まないよう && でつなぐ（|| の左の subshell には set -e が
## 効かない）。
SCRIPT_BIN := tmp/bin
RUN_SCRIPT = $(GO_TOOL) sh -c 'set -eu; export GOWORK=off; mkdir -p $(SCRIPT_BIN); \
	(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && find "$$PWD/$(SCRIPT_BIN)" -maxdepth 1 -type d -name ".run.$(1).*" -mmin +1440 -exec rm -rf {} +) 2>/dev/null || true; \
	d=$$(mktemp -d "$$PWD/$(SCRIPT_BIN)/.run.$(1).XXXXXX"); \
	(go -C scripts build -o "$$d/$(1)" ./$(1)) || { rc=$$?; rmdir "$$d" || true; exit $$rc; }; \
	rc=0; sig=0; { "$$d/$(1)" $(2) <&3 3<&- & } 3<&0; p=$$!; trap '"'"'sig=1; kill -s TERM "$$p" 2>/dev/null || true'"'"' TERM INT HUP; \
	wait "$$p" || rc=$$?; if [ "$$sig" = 1 ] && [ "$$rc" -gt 128 ]; then rc=0; wait "$$p" || rc=$$?; fi; (unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && rm -rf "$$d") || true; exit $$rc'

## 道具をビルドだけする（起動しない）。同じ置き場の別の道具が、ビルドしたものを tmp/bin/<道具> から起動する。一時ディレクトリへ
## ビルドしてから mv で置き換える（rename は同じ FS の中で原子的で、並行のビルドが書きかけの binary を読まない）。
BUILD_SCRIPT_HOST = sh -c 'set -eu; export GOWORK=off; mkdir -p $(SCRIPT_BIN); d=$$(mktemp -d "$$PWD/$(SCRIPT_BIN)/.build.XXXXXX"); \
	(go -C scripts build -o "$$d/$(1)" ./$(1)) || { rc=$$?; rmdir "$$d" || true; exit $$rc; }; mv -f "$$d/$(1)" "$$PWD/$(SCRIPT_BIN)/$(1)"; rmdir "$$d"'

## 提供段のコンテナに無い前提を要する道具の起動。RUN_SCRIPT と同じく直下で実行する。
##
## どの前提に当たるかは呼び出し元の .mk のコメントが持つ（.makefiles/README.md）。
RUN_SCRIPT_HOST = sh -c 'set -eu; export GOWORK=off; mkdir -p $(SCRIPT_BIN); \
	(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && find "$$PWD/$(SCRIPT_BIN)" -maxdepth 1 -type d -name ".run.$(1).*" -mmin +1440 -exec rm -rf {} +) 2>/dev/null || true; \
	d=$$(mktemp -d "$$PWD/$(SCRIPT_BIN)/.run.$(1).XXXXXX"); \
	(go -C scripts build -o "$$d/$(1)" ./$(1)) || { rc=$$?; rmdir "$$d" || true; exit $$rc; }; \
	rc=0; sig=0; { "$$d/$(1)" $(2) <&3 3<&- & } 3<&0; p=$$!; trap '"'"'sig=1; kill -s TERM "$$p" 2>/dev/null || true'"'"' TERM INT HUP; \
	wait "$$p" || rc=$$?; if [ "$$sig" = 1 ] && [ "$$rc" -gt 128 ]; then rc=0; wait "$$p" || rc=$$?; fi; (unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && rm -rf "$$d") || true; exit $$rc'

## token は起動する道具にだけ渡す。build では、token とコマンドラインの変数を運ぶ MAKEFLAGS を外す。
## $(3) は道具が token を読む環境変数の名前（既定 GITHUB_TOKEN）。
RUN_SCRIPT_HOST_GITHUB = sh -c 'set -eu; export GOWORK=off; mkdir -p $(SCRIPT_BIN); \
	(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && find "$$PWD/$(SCRIPT_BIN)" -maxdepth 1 -type d -name ".run.$(1).*" -mmin +1440 -exec rm -rf {} +) 2>/dev/null || true; \
	d=$$(mktemp -d "$$PWD/$(SCRIPT_BIN)/.run.$(1).XXXXXX"); \
	(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go -C scripts build -o "$$d/$(1)" ./$(1)) || { rc=$$?; rmdir "$$d" || true; exit $$rc; }; \
	rc=0; sig=0; { $(or $(3),GITHUB_TOKEN)="$${$(or $(3),GITHUB_TOKEN):-$$(gh auth token 2>/dev/null || true)}" "$$d/$(1)" $(2) <&3 3<&- & } 3<&0; p=$$!; trap '"'"'sig=1; kill -s TERM "$$p" 2>/dev/null || true'"'"' TERM INT HUP; \
	wait "$$p" || rc=$$?; if [ "$$sig" = 1 ] && [ "$$rc" -gt 128 ]; then rc=0; wait "$$p" || rc=$$?; fi; (unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && rm -rf "$$d") || true; exit $$rc'

## RUN_SCRIPT_HOST_GITHUB の、前置きとして使う形。引数はすべて後ろに続けて渡す。$(2) は token の環境変数の名前。
RUN_SCRIPT_HOST_GITHUB_ARGS = sh -c 'set -eu; export GOWORK=off; mkdir -p $(SCRIPT_BIN); \
	(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && find "$$PWD/$(SCRIPT_BIN)" -maxdepth 1 -type d -name ".run.$(1).*" -mmin +1440 -exec rm -rf {} +) 2>/dev/null || true; \
	d=$$(mktemp -d "$$PWD/$(SCRIPT_BIN)/.run.$(1).XXXXXX"); \
	(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go -C scripts build -o "$$d/$(1)" ./$(1)) || { rc=$$?; rmdir "$$d" || true; exit $$rc; }; \
	rc=0; sig=0; { $(or $(2),GITHUB_TOKEN)="$${$(or $(2),GITHUB_TOKEN):-$$(gh auth token 2>/dev/null || true)}" "$$d/$(1)" "$$@" <&3 3<&- & } 3<&0; p=$$!; trap '"'"'sig=1; kill -s TERM "$$p" 2>/dev/null || true'"'"' TERM INT HUP; \
	wait "$$p" || rc=$$?; if [ "$$sig" = 1 ] && [ "$$rc" -gt 128 ]; then rc=0; wait "$$p" || rc=$$?; fi; (unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && rm -rf "$$d") || true; exit $$rc' $(1)

## RUN_SCRIPT_HOST の、前置きとして使う形。引数はすべて後ろに続けて渡す（sh -c の本文に埋めない）。build では token と
## MAKEFLAGS を外す（起動した道具には残る）。
RUN_SCRIPT_HOST_ARGS = sh -c 'set -eu; export GOWORK=off; mkdir -p $(SCRIPT_BIN); \
	(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && find "$$PWD/$(SCRIPT_BIN)" -maxdepth 1 -type d -name ".run.$(1).*" -mmin +1440 -exec rm -rf {} +) 2>/dev/null || true; \
	d=$$(mktemp -d "$$PWD/$(SCRIPT_BIN)/.run.$(1).XXXXXX"); \
	(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go -C scripts build -o "$$d/$(1)" ./$(1)) || { rc=$$?; rmdir "$$d" || true; exit $$rc; }; \
	rc=0; sig=0; { "$$d/$(1)" "$$@" <&3 3<&- & } 3<&0; p=$$!; trap '"'"'sig=1; kill -s TERM "$$p" 2>/dev/null || true'"'"' TERM INT HUP; \
	wait "$$p" || rc=$$?; if [ "$$sig" = 1 ] && [ "$$rc" -gt 128 ]; then rc=0; wait "$$p" || rc=$$?; fi; (unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && rm -rf "$$d") || true; exit $$rc' $(1)

## literal_value は、変数 $(1) の値を返す。コマンドラインと環境から来た値は make に展開させず字面のまま返す
## （ref の名前は $ を含みうる）。Makefile の中の既定は展開する。
literal_value = $(if $(filter command environment,$(firstword $(origin $(1)))),$(value $(1)),$($(1)))
