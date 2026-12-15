## 実環境テストの複製を走らせる use case を選ぶ（ADR-0401 決定8）。判定は scripts/replica-scope が持つ。
## hcl-input.mk は moved.mk が読み込む。

RS_ROOTS = usecases modules
RS_DECLS = scripts/replica-test/expected
RS_OUT = tmp/replica-scope

.PHONY: replica-scope ## 実環境テストの複製を走らせる use case を、BASE（最後に検証が成功した run の head の SHA）の木と比べて選び、tmp/replica-scope/targets.json へ書く
replica-scope:
	@rm -rf $(RS_OUT)/base $(RS_OUT)/base-input $(RS_OUT)/head
	@mkdir -p $(RS_OUT)/base-input $(RS_OUT)/head
	@$(call RUN_SCRIPT_HOST,replica-scope,base -sha "$(BASE)" -out $(RS_OUT)/base)
	@$(call HCL_TALLY,$(RS_OUT)/base,$(RS_OUT)/base-input,$(RS_ROOTS))
	@$(call HCL_INPUT,$(RS_OUT)/base,$(RS_OUT)/base-input,$(RS_ROOTS))
	@$(call HCL_TALLY,.,$(RS_OUT)/head,$(RS_ROOTS))
	@$(call HCL_INPUT,.,$(RS_OUT)/head,$(RS_ROOTS))
	@$(call RUN_SCRIPT_HOST,replica-scope,compare -base $(RS_OUT)/base-input/hcl-input.json -head $(RS_OUT)/head/hcl-input.json -base-decls $(RS_OUT)/base/$(RS_DECLS) -head-decls $(RS_DECLS) -out $(RS_OUT)/targets.json)

.PHONY: replica-scope-all ## 実環境テストの複製を、比べずにすべての use case で走らせると tmp/replica-scope/targets.json へ書く（手動の起動と、比べる相手を決められない起動）
replica-scope-all:
	@mkdir -p $(RS_OUT)
	@$(call RUN_SCRIPT_HOST,replica-scope,all -decls $(RS_DECLS) -out $(RS_OUT)/targets.json)

.PHONY: replica-scope-ci ## [CI] 比べる相手（この workflow が最後に成功した run の head）を読み、走らせる use case を選んで GITHUB_OUTPUT の targets へ書く。相手が無いか比べられなければ、すべての use case
replica-scope-ci:
	@mkdir -p $(RS_OUT)
	@$(call RUN_SCRIPT_HOST_GITHUB,replica-scope,pick -out $(RS_OUT)/base.txt,GH_TOKEN)
	@unset GH_TOKEN GITHUB_TOKEN; if [ -s $(RS_OUT)/base.txt ]; then $(MAKE) --no-print-directory replica-scope BASE="$$(cat $(RS_OUT)/base.txt)" || $(MAKE) --no-print-directory replica-scope-all; else $(MAKE) --no-print-directory replica-scope-all; fi
	@unset GH_TOKEN GITHUB_TOKEN; $(call RUN_SCRIPT_HOST,replica-scope,publish -in $(RS_OUT)/targets.json)
