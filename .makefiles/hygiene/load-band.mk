## 手元の hook の重い検査を、ホストの負荷に応じて CI に任せる入口
##
## 帯の閾値と、読めないときと CI の中での扱いは scripts/agent/load-band が持つ（scripts/README.md の load-band の行）。
## ここが持つのは、.lefthook.yaml の pre-commit の名前と道具の起動だけである。CI は gate-* を呼ばず、元の入口を呼ぶ。
## 道具はホストの負荷を読むので、RUN_SCRIPT ではなく RUN_SCRIPT_HOST で起動する。

# 値を出す入口なので、ai- の静かに走らせる入口で包まない。gate-* は CI に任せたことを出力でだけ伝える。
override AI_QUIET_EXCLUDE += load-status gate-%

.PHONY: load-status ## ホストの負荷の帯と、帯を決めた根拠を出す
# host(agent/load-band): host-state — ホストの負荷（sysctl・/proc/loadavg）を読む
load-status:
	@$(call RUN_SCRIPT_HOST,agent/load-band,status)

.PHONY: gate-go-test ## 負荷が飽和していなければ go-test を走らせ、飽和していれば、この commit で CI が走らせるときだけ任せる
# host(agent/load-band): make — 子の make を起動する
gate-go-test:
	@$(call RUN_SCRIPT_HOST_ARGS,agent/load-band) gate -make "$(MAKE)" go-test

.PHONY: gate-tf-validate-test ## 負荷が飽和していなければ tf-validate・tf-test・tf-policy・check-plan-expected を走らせ、飽和していれば、この commit で CI が走らせるときだけ任せる
# host(agent/load-band): make — 子の make を起動する
gate-tf-validate-test:
	@$(call RUN_SCRIPT_HOST_ARGS,agent/load-band) gate -make "$(MAKE)" tf-validate-test

.PHONY: gate-tf-lint ## 負荷が飽和していなければ tf-lint を走らせ、飽和していれば、この commit で CI が走らせるときだけ任せる
# host(agent/load-band): make — 子の make を起動する
gate-tf-lint:
	@$(call RUN_SCRIPT_HOST_ARGS,agent/load-band) gate -make "$(MAKE)" tf-lint

.PHONY: gate-infra-code-gate ## 負荷が飽和していなければ infra-code-gate を走らせ、飽和していれば、この commit で CI が走らせるときだけ任せる
# host(agent/load-band): make — 子の make を起動する
gate-infra-code-gate:
	@$(call RUN_SCRIPT_HOST_ARGS,agent/load-band) gate -make "$(MAKE)" infra-code-gate

.PHONY: gate-resource-order-check ## 負荷が飽和していなければ resource-order-check を走らせ、飽和していれば、この commit で CI が走らせるときだけ任せる
# host(agent/load-band): make — 子の make を起動する
gate-resource-order-check:
	@$(call RUN_SCRIPT_HOST_ARGS,agent/load-band) gate -make "$(MAKE)" resource-order-check

.PHONY: gate-layer-check ## 負荷が飽和していなければ layer-check を走らせ、飽和していれば、この commit で CI が走らせるときだけ任せる
# host(agent/load-band): make — 子の make を起動する
gate-layer-check:
	@$(call RUN_SCRIPT_HOST_ARGS,agent/load-band) gate -make "$(MAKE)" layer-check

.PHONY: gate-root-check ## 負荷が飽和していなければ root-check を走らせ、飽和していれば、この commit で CI が走らせるときだけ任せる
# host(agent/load-band): make — 子の make を起動する
gate-root-check:
	@$(call RUN_SCRIPT_HOST_ARGS,agent/load-band) gate -make "$(MAKE)" root-check
