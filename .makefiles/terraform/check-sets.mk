## CI の job が呼ぶ検査の組（ADR-0501 決定4・6・28）
##
## 組の一覧は scripts/lib/checkset が持ち、走らせて検査ごとに名前と合否を1行ずつ出すのは scripts/check-set が持つ。
## ここが持つのは入口と、子の make が検査の通過を印に残すレシピだけである（ADR-0702 決定24・25）。入口の名前が組の名前。
## terraform-gates.yaml の tf-lint・tf-validate-test の job と、sample-remove-check.yaml の取り除いた後の木の job が呼ぶ。
## PR の木の Security の道具は、道具ごとの workflow が道具の入口を直に呼ぶ（iac-scan を呼ぶのは取り除いた後の木だけ）。

# check-set はホストで走らせる: 子の make が RUNNER_MODE に応じて検査の前置き（ツールランナーの docker を含む）を選び、
# terraform などホストの道具を起動する。
CHECK_SET = @$(call RUN_SCRIPT_HOST,check-set,run -set $@ -make "$(MAKE)" -out tmp/check-set)

check-set-passed/%: %
	@$(if $(CHECK_SET_DIR),,$(error CHECK_SET_DIR は check-set が渡します))touch "$(CHECK_SET_DIR)/$*"

.PHONY: tf-static-check ## TFLint と HCL の Conftest の検査と ops-migrate の制御ファイルの検査をまとめて走らせる（moved-detect を除く）
tf-static-check:
	$(CHECK_SET)

.PHONY: tf-validate-test ## terraform validate と terraform test と bootstrap の plan の期待値の検査をまとめて走らせる
tf-validate-test:
	$(CHECK_SET)

.PHONY: iac-scan ## Security の4つの道具（Checkov・KICS・Semgrep・Trivy の config）をまとめて走らせる
iac-scan:
	$(CHECK_SET)
