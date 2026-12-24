## CI の job が呼ぶ検査の組（ADR-0501 決定4・6・28）
##
## 組の一覧は scripts/lib/checkset が持ち、走らせて検査ごとに名前と合否を1行ずつ出すのは scripts/release/check-set が持つ。
## ここが持つのは入口と、子の make が検査の通過を印に残すレシピだけである（ADR-0702 決定24・25）。入口の名前が組の名前。
## terraform-gates.yaml の tf-lint・tf-validate-test の job ほかの CI の job が呼ぶ。
## PR の木の Security の道具は、道具ごとの workflow が道具の入口を直に呼ぶ。

# check-set はホストで走らせる: 子の make が RUNNER_MODE に応じて検査の前置き（ツールランナーの docker を含む）を選び、
# terraform などホストの道具を起動する。入口の行はこの字面のまま書く: infra-code-gate がこの形だけを読み、組の検査を
# lib/checkset から辿る（ADR-0103 決定14）。

check-set-passed/%: %
	@$(if $(CHECK_SET_DIR),,$(error CHECK_SET_DIR は組の入口の起動が渡します))touch "$(CHECK_SET_DIR)/$*"

.PHONY: tf-static-check ## TFLint と HCL の Conftest の検査と ops-migrate の制御ファイルの検査をまとめて走らせる（moved-detect を除く）
# host(release/check-set): make — 子の make を起動し、子がホストの terraform や docker を起動する
tf-static-check:
	@$(call RUN_SCRIPT_HOST,release/check-set,run -set $@ -make "$(MAKE)")

.PHONY: tf-validate-test ## terraform validate と terraform test と bootstrap の plan の期待値の検査をまとめて走らせる
# host(release/check-set): make — 子の make を起動し、子がホストの terraform や docker を起動する
tf-validate-test:
	@$(call RUN_SCRIPT_HOST,release/check-set,run -set $@ -make "$(MAKE)")

.PHONY: iac-scan ## Security の4つの道具（Checkov・KICS・Semgrep・Trivy の config）をまとめて走らせる
# host(release/check-set): make — 子の make を起動し、子がホストの terraform や docker を起動する
iac-scan:
	@$(call RUN_SCRIPT_HOST,release/check-set,run -set $@ -make "$(MAKE)")
