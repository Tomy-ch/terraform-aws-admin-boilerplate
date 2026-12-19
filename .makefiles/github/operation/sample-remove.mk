## サンプルの除去（scripts/sample-remove）
##
## 何をサンプルとし、どう印を置くかは scripts/README.md の sample-remove 行が持つ。

.PHONY: sample-remove-check ## サンプルの印と manifest を検査（書き換えなし・CI 用）
sample-remove-check:
	@$(call RUN_SCRIPT,sample-remove,check)

.PHONY: setup-remove-samples ## サンプル（SonarCloud・dependency-review を含む）を取り除き、egress の生成物を作り直す。DRY_RUN=1 で計画だけを表示
# 取り除いた後に、印を持てない生成物（workflow の bullfrog の区間）を .github/egress.toml から作り直す。DRY_RUN では何も書かないので、
# 作り直す対象が無く、作り直さない（作り直すことだけを1行で示す）。作り直しが落ちたら、取り除いた後の木で make egress-apply を
# 打ち直す（この入口は取り除くと消える）。
setup-remove-samples:
	@$(call RUN_SCRIPT,sample-remove,apply$(if $(DRY_RUN), --dry-run,))
	@$(if $(DRY_RUN),echo "（本実行は、取り除いた後に make egress-apply で workflow の bullfrog の区間を作り直す）",$(MAKE) --no-print-directory egress-apply)
