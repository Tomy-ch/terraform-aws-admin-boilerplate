## .makefiles/README.md の生成区間の生成と照合（scripts/lint/makefiles-readme）
##
## 何を生成し何を誤りにするかは scripts/README.md の makefiles-readme 行が持つ。

.PHONY: makefiles-readme-apply ## .makefiles/README.md のターゲットの表を make target の宣言から生成
makefiles-readme-apply:
	@$(call RUN_SCRIPT,lint/makefiles-readme,apply)

.PHONY: makefiles-readme-check ## .makefiles/README.md のターゲットの表が make target の宣言どおりか検証（書き換えなし）
makefiles-readme-check:
	@$(call RUN_SCRIPT,lint/makefiles-readme,check)
