# Codex CLI と Claude Code の設定を支える入口。何をどこに置くかは .codex/README.md と .claude/README.md が持つ。

# Codex のログインはホストに在るので、ホストで走らせる。
.PHONY: sync-ai-handoff ## sync-ai の移植の契約を Codex へ非対話で渡し、対象の変更を報告する（CONTRACT=<tmp/skills/sync-ai/ の下の契約> TARGETS="<.codex/skills/<name> か .codex/agents/<file>> ..."、モデルは MODEL=、上限は TIMEOUT=<Go の期間>）
# host(agent/sync-ai): agent-cli — ホストにログインした Codex の CLI を起動する
sync-ai-handoff:
	@$(call RUN_SCRIPT_HOST_ARGS,agent/sync-ai) -contract "$(CONTRACT)"$(foreach t,$(TARGETS), -target "$(t)")$(if $(MODEL), -model "$(MODEL)")$(if $(TIMEOUT), -timeout "$(TIMEOUT)")

.PHONY: agent-rules-apply ## エージェントに走らせない・確かめてから走らせる操作の Codex の rules（.codex/rules/）と、hook の表を含む Claude Code の設定（.claude/settings.json）と Codex の hook（.codex/hooks.json）を宣言から生成
agent-rules-apply:
	@$(call RUN_SCRIPT,agent/agent-rules,apply)

.PHONY: agent-rules-check ## .codex/rules/ と .claude/settings.json と .codex/hooks.json が宣言どおりか検証（書き換えなし。無い生成物もずれとする）
agent-rules-check:
	@$(call RUN_SCRIPT,agent/agent-rules,check)

# 1回目の build に binary の入力の hash を計算させ、その値を埋め込んで build し直す（agent-hook は起動のたびに今の source
# と照らす）。1回目と2回目の間は tmp/bin/agent-hook が hash を持たず、command-guard は古い binary として判定して知らせ、ほかの hook は判定せずに知らせる（.claude/README.md）。
# どこかで落ちたら、build の前の binary に戻し、前の binary が無ければ途中の binary を取り除く（hash を持たない binary を残さない）。
# build の間は印（.agent-hook.build.running）を置き、10分の内の印が在れば始めない。手で打つ build と、古い binary が起動する作り直し
# （agent-hook rebuild）が、同じ binary と .agent-hook.prev を書き合わないため。
.PHONY: agent-hook-build ## Claude Code と Codex の hook の binary（tmp/bin/agent-hook）を、入力の hash を埋め込んで build
# host(agent/agent-hook): agent-hook,make,host-state,git — Claude Code と Codex の hook（.claude/settings.json と .codex/hooks.json から scripts/agent/agent-hook/launch.sh）がホストで起動し、作業の窓の置き場を読み書きし、送出の make と binary の作り直しの make を起動し、セッションの開始で origin のリリースの線の ref を git fetch する
agent-hook-build:
	@set -eu; b="$(SCRIPT_BIN)/agent-hook"; p="$(SCRIPT_BIN)/.agent-hook.prev"; m="$(SCRIPT_BIN)/.agent-hook.build.running"; \
	if [ -n "$$(find "$$m" -mmin -10 2>/dev/null)" ]; then \
		echo "❌ agent-hook: 別の build が走っています（$${m}）。終わってから走らせてください" >&2; exit 1; \
	fi; \
	mkdir -p "$(SCRIPT_BIN)"; touch "$$m"; trap 'rm -f "$$m"' EXIT; \
	restore() { if [ -f "$$p" ]; then mv -f "$$p" "$$b"; else rm -f "$$b"; fi; }; \
	if [ -f "$$b" ]; then cp -p "$$b" "$$p.tmp"; mv -f "$$p.tmp" "$$p"; fi; \
	trap 'restore; exit 130' INT HUP TERM; \
	if ! { $(call BUILD_SCRIPT_HOST,agent/agent-hook) && \
		AGENT_HOOK_BUILD_ID=$$("./$$b" identity -root "$$PWD") && export AGENT_HOOK_BUILD_ID && \
		$(call BUILD_SCRIPT_HOST,agent/agent-hook,-ldflags "-X main.buildID=$$AGENT_HOOK_BUILD_ID"); }; then \
		restore; \
		echo "❌ agent-hook: build に失敗しました。build の前の binary が在れば戻し、無ければ途中の binary を取り除きました" >&2; exit 1; \
	fi; \
	trap 'exit 130' INT HUP TERM; \
	if [ -f "$$p" ]; then mv -f "$$p" "$(SCRIPT_BIN)/.agent-hook.last"; fi
	@echo "✅ agent-hook: $(SCRIPT_BIN)/agent-hook を build しました"

override AI_QUIET_EXCLUDE += sync-ai-handoff
