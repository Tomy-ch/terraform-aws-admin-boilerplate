## CI の job が呼ぶ検査の組（ADR-0501 決定4・6・28）
##
## terraform-gates.yaml と sample-remove-check.yaml（取り除いた後の木）が同じ組を呼ぶ。どの検査を走らせるかの一覧は
## ここだけが持つ。組は1回の子の make で -k に走らせ（tf-init などの前提を共有する）、検査ごとに名前と合否を1行ずつ出し、
## どれかが落ちれば子の make の終了コードで落ちる。

CHECK_SET_OUT = tmp/check-set
TF_STATIC_CHECKS = tf-lint resource-order-check layer-check root-check moved-verify ops-migrate-check
TF_VALIDATE_TEST_CHECKS = tf-validate tf-test check-plan-expected
IAC_SCAN_CHECKS = checkov kics semgrep trivy-config

# $(1): 組の名前、$(2): 検査の一覧。
define CHECK_SET
	@rm -rf "$(CHECK_SET_OUT)/$(1)" && mkdir -p "$(CHECK_SET_OUT)/$(1)"
	@rc=0; $(MAKE) --no-print-directory -k CHECK_SET_NAME=$(1) $(addprefix check-set-passed/,$(2)) || rc=$$?; \
	for c in $(2); do if [ -e "$(CHECK_SET_OUT)/$(1)/$$c" ]; then echo "✅ $$c"; else echo "❌ $$c"; [ "$$rc" -ne 0 ] || rc=1; fi; done; exit $$rc
endef

check-set-passed/%: %
	@touch "$(CHECK_SET_OUT)/$(CHECK_SET_NAME)/$*"

.PHONY: tf-static-check ## TFLint と HCL の Conftest の検査と ops-migrate の制御ファイルの検査をまとめて走らせる（moved-detect を除く）
tf-static-check:
	$(call CHECK_SET,tf-static-check,$(TF_STATIC_CHECKS))

.PHONY: tf-validate-test ## terraform validate と terraform test と bootstrap の plan の期待値の検査をまとめて走らせる
tf-validate-test:
	$(call CHECK_SET,tf-validate-test,$(TF_VALIDATE_TEST_CHECKS))

.PHONY: iac-scan ## Security の4つの道具（Checkov・KICS・Semgrep・Trivy の config）をまとめて走らせる
iac-scan:
	$(call CHECK_SET,iac-scan,$(IAC_SCAN_CHECKS))
