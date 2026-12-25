# テスト用の木 P。読み取りの recipe の見出しに `;` の recipe を足した ci-trail、説明を外した明示の規則、左辺に ./ を
# 付けた setup- の規則を持つ（別の木を読む guard の fixture）。

override AI_QUIET_PREFIX := ai-

.PHONY: .ai-quiet-always
$(AI_QUIET_PREFIX)%: .ai-quiet-always
	@echo quiet $*

.PHONY: ci-trail ## CI の run の拒否を引く（RAW=1 で原文）
ci-trail: ; @true
	@set -eu; unset_env=$$($(call TF_LOCAL,env-unset)); region=$$($(call TF_LOCAL,region "$(TF_BASE)/env/admin/identity")); env $$unset_env AWS_PROFILE="$$LOCAL_PROFILE" AWS_EC2_METADATA_DISABLED=true $(call RUN_SCRIPT_HOST_ARGS,release/ci-trail) -run "$(RUN)" -attempt "$(ATTEMPT)" -root-region "$$region" -regions-file "$(TF_BASE)/modules/default-regions/outputs.tf"$(if $(SINCE), -since "$(SINCE)")$(if $(MEMBER_PROFILE), -member-profile "$(MEMBER_PROFILE)")$(if $(filter 1,$(RAW)), -raw)

setup-organization-baseline-ec2-report:
	$(call SETUP_RUN,ec2-report,-usecase "$(SETUP_USECASE)" -env "$$SETUP_MEMBER_ENV" -ou "$$SETUP_OU"$(if $(filter 1,$(IDS)), -ids))

.PHONY: report-all ## まとめて
report-all: ./setup-organization-baseline-ec2-report
	@echo all

./setup-example: ; @true

.PHONY: lint ## 検査
lint:
	@echo lint
