# Codex CLI と Claude Code の設定を支える入口。何をどこに置くかは .codex/README.md と .claude/README.md が持つ。

# Codex のログインはホストに在るので、ホストで走らせる。
.PHONY: sync-ai-handoff ## sync-ai の移植の契約を Codex へ非対話で渡し、対象の変更を報告する（CONTRACT=<tmp/skills/sync-ai/ の下の契約> TARGETS="<.codex/skills/<name> か .codex/agents/<file>> ..."、モデルは MODEL=、上限は TIMEOUT=<Go の期間>）
# host(sync-ai): agent-cli — ホストにログインした Codex の CLI を起動する
sync-ai-handoff:
	@$(call RUN_SCRIPT_HOST_ARGS,sync-ai) -contract "$(CONTRACT)"$(foreach t,$(TARGETS), -target "$(t)")$(if $(MODEL), -model "$(MODEL)")$(if $(TIMEOUT), -timeout "$(TIMEOUT)")

.PHONY: agent-rules-apply ## エージェントに走らせない・確かめてから走らせる操作の Codex の rules（.codex/rules/）と Claude Code の設定（.claude/settings.json）を宣言から生成
agent-rules-apply:
	@$(call RUN_SCRIPT,agent-rules,apply)

.PHONY: agent-rules-check ## .codex/rules/ と .claude/settings.json が宣言どおりか検証（書き換えなし。無い生成物もずれとする）
agent-rules-check:
	@$(call RUN_SCRIPT,agent-rules,check)

# Claude Code の hook がホストで起動するので、ホストで build する。1回目の build（agent-hook-identity）に binary の
# 入力の hash を計算させ、その値を埋め込んで build し直す（agent-hook は起動のたびに今の source と照らす）。
.PHONY: agent-hook-build ## Claude Code の hook の binary（tmp/bin/agent-hook）を、入力の hash を埋め込んで build
agent-hook-build:
	@set -eu; export GOWORK=off; mkdir -p $(SCRIPT_BIN); \
	(unset MAKEFLAGS MFLAGS; go -C scripts build -o "$$PWD/$(SCRIPT_BIN)/agent-hook-identity" ./agent-hook); \
	id=$$("./$(SCRIPT_BIN)/agent-hook-identity" identity -root "$$PWD"); \
	(unset MAKEFLAGS MFLAGS; go -C scripts build -ldflags "-X main.buildID=$$id" -o "$$PWD/$(SCRIPT_BIN)/agent-hook" ./agent-hook); \
	echo "✅ agent-hook: $(SCRIPT_BIN)/agent-hook を build しました"

override AI_QUIET_EXCLUDE += sync-ai-handoff
