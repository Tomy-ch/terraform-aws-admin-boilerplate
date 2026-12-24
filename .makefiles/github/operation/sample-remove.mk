## サンプルの除去（scripts/release/sample-remove）
##
## 何をサンプルとし、どう印を置くかは scripts/README.md の sample-remove 行が持つ。

.PHONY: sample-remove-check ## サンプルの印と manifest を検査（書き換えなし・CI 用）
sample-remove-check:
	@$(call RUN_SCRIPT,release/sample-remove,check)

.PHONY: sample-remove-paths-apply ## 取り除いた後の木で線の検証の検査を走らせる検査（removed-tree-verify）の paths を、manifest と印から導いて checks.json へ書く
sample-remove-paths-apply:
	@$(call RUN_SCRIPT,release/sample-remove,paths-apply)

.PHONY: setup-remove-samples ## サンプル（SonarCloud・dependency-review を含む）を取り除き、検査の呼び出し・egress・.makefiles/README.md の表・Codex の rules の生成物を作り直す。DRY_RUN=1 で計画だけを表示
# 取り除いた後に、印を持てない生成物を作り直す。子の make は取り除いた後の木を読み直す。DRY_RUN では何も書かないので
# 作り直さない。作り直しが落ちたら、取り除いた後の木で make check-callers-apply egress-apply makefiles-readme-apply agent-rules-apply を
# 打ち直す（この入口は取り除くと消える）。
setup-remove-samples:
	@$(call RUN_SCRIPT,release/sample-remove,apply$(if $(DRY_RUN), --dry-run,))
	@$(if $(DRY_RUN),echo "（本実行は、取り除いた後に make check-callers-apply egress-apply makefiles-readme-apply agent-rules-apply で生成物を作り直す）",$(MAKE) --no-print-directory check-callers-apply egress-apply makefiles-readme-apply agent-rules-apply)
