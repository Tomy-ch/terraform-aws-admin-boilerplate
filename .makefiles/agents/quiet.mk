# エージェントが target を静かに走らせる入口（make ai-<target>）。使い方と対象外の扱いは .makefiles/README.md、
# 判定とログは scripts/agent/ai-quiet。

# clean-ai-logs が rm -rf する先なので、コマンドラインから置き換えさせない。scripts/agent/ai-quiet へも渡す。
override AI_LOG_DIR := tmp/ai-logs

.PHONY: clean-ai-logs ## make ai-<target> のログ（tmp/ai-logs）を消す
clean-ai-logs:
	@rm -rf -- '$(AI_LOG_DIR)'

# 接頭辞は scripts/agent/agent-rules と scripts/lint/skill-lint もここから読む。
override AI_QUIET_PREFIX := ai-

# ホストで走らせる: 子の make が RUNNER_MODE に応じて検査の前置きを選ぶ。MAKE を行に置くのは、make がこの行を
# 再帰の起動として扱い、jobserver と -n を子へ渡すため。
.PHONY: .ai-quiet-always
# host(agent/ai-quiet): make — 子の make を起動し、子が RUNNER_MODE に応じて検査の前置きを選ぶ
$(AI_QUIET_PREFIX)%: .ai-quiet-always
	@MAKE='$(MAKE)' $(call RUN_SCRIPT_HOST_ARGS,agent/ai-quiet) -prefix '$(AI_QUIET_PREFIX)' -log-dir '$(AI_LOG_DIR)' -target '$(subst ','\'',$*)' -exclude '$(subst ','\'',$(AI_QUIET_EXCLUDE))'
