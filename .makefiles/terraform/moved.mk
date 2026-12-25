## 判定の規則は conftest/hcl/moved/README.md を参照（ADR-0202 決定6）。

include .makefiles/terraform/hcl-input.mk

MV_ROOTS = usecases modules env
MV_POLICY = conftest/hcl/lib conftest/hcl/moved
MV_REGO = conftest/hcl/moved/moved.rego
MV_NS ?= moved
MV_OUT = tmp/moved-check
MV_FIXTURES = conftest/hcl/lib/fixtures conftest/hcl/moved/fixtures

.PHONY: moved-check ## 内部の resource address の変更が、同じ変更で moved か removed を持つことを、最初の親の木と比べて検査する
moved-check: moved-verify moved-detect

.PHONY: moved-verify ## moved の検査の Rego のテストを走らせ、各 deny に違反と非違反のテストがあることを検査
moved-verify:
	$(call HCL_VERIFY,$(MV_OUT)/verify,$(MV_POLICY),$(MV_FIXTURES),$(MV_NS))

# moved-check は、base も git（cat-file・archive）で読むだけなので、どれもツールランナーで起動する（共通の git ディレクトリを読み取り専用で mount する）。
.PHONY: moved-detect ## 最初の親の木と HEAD の木の resource と module の宣言を比べ、消えた宣言の moved・removed を検査する
moved-detect:
	@rm -rf $(MV_OUT)/base $(MV_OUT)/base-input $(MV_OUT)/head
	@mkdir -p $(MV_OUT)/base-input $(MV_OUT)/head
	@$(call RUN_SCRIPT,terraform/moved-check,base -out $(MV_OUT)/base)
	@$(call HCL_TALLY,$(MV_OUT)/base,$(MV_OUT)/base-input,$(MV_ROOTS))
	@$(call HCL_INPUT,$(MV_OUT)/base,$(MV_OUT)/base-input,$(MV_ROOTS))
	@$(call RUN_SCRIPT,terraform/moved-check,bundle -doc $(MV_OUT)/base-input/hcl-input.json -counts $(MV_OUT)/base-input/hcl-counts.json -out $(MV_OUT)/moved-base.json)
	@$(call RUN_SCRIPT,terraform/moved-check,envs -branches .github/settings/branches.json -out $(MV_OUT)/deploy-envs.json)
	@$(call HCL_TALLY,.,$(MV_OUT)/head,$(MV_ROOTS))
	@$(call HCL_INPUT,.,$(MV_OUT)/head,$(MV_ROOTS))
	-@$(GO_TOOL) $(CONFTEST_BIN) test $(foreach p,$(MV_POLICY),-p $(p)) --data $(MV_OUT)/moved-base.json --data $(MV_OUT)/head/hcl-counts.json --data $(MV_OUT)/deploy-envs.json \
		--namespace $(MV_NS) --no-color -o json $(MV_OUT)/head/hcl-input.json > $(MV_OUT)/result.json
	@$(call RUN_SCRIPT,aws/tf-local,policy-result -namespace $(MV_NS) -rego $(MV_REGO) $(MV_OUT)/result.json)
