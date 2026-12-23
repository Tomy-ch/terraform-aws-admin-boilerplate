# エージェントが target を静かに走らせる入口（make ai-<target>）。使い方と対象外の扱いは .makefiles/README.md が持つ。

# clean-ai-logs が rm -rf する先なので、コマンドラインから置き換えさせない。
override AI_LOG_DIR := tmp/ai-logs

# 出力そのものが値になる target。
AI_QUIET_EXCLUDE += base-branch help

.PHONY: clean-ai-logs ## make ai-<target> のログ（tmp/ai-logs）を消す
clean-ai-logs:
	@rm -rf -- '$(AI_LOG_DIR)'

# make 3.81 はパターン固有の変数の値で $* を展開しないので、レシピの中で置き換える。
ai-%: .ai-quiet-always
	@target='$(subst ','\'',$*)'; \
	case $$target in \
		''|-*|*/*|*=*|ai-*) printf 'make ai-%s: 静かに走らせられる target の名前ではありません\n' "$$target" >&2; exit 2 ;; \
	esac; \
	if [ -n '$(if $(filter $(AI_QUIET_EXCLUDE),$*),1)' ]; then \
		printf 'make ai-%s: 出力そのものが値になる target なので、make %s で呼んでください\n' "$$target" "$$target" >&2; exit 2; \
	fi; \
	mkdir -p '$(AI_LOG_DIR)'; \
	log='$(AI_LOG_DIR)'/"$$target".txt; \
	$(MAKE) --no-print-directory -- "$$target" > "$$log" 2>&1; \
	status=$$?; \
	if [ "$$status" -ne 0 ]; then \
		printf 'make %s が exit %s で失敗しました。ログ: %s\n' "$$target" "$$status" "$$log" >&2; \
	fi; \
	exit "$$status"

# 同じ名前のファイルが在っても ai-% のレシピを走らせる。
.ai-quiet-always:
