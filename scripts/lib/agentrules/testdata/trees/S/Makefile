# テスト用の木 S。分類ごとの target を1つずつ持つ（scripts/lib/agentrules の fixture）。

override AI_QUIET_PREFIX := ai-

.PHONY: .ai-quiet-always
$(AI_QUIET_PREFIX)%: .ai-quiet-always
	@echo quiet $*

.PHONY: lint ## 検査
lint:
	@echo lint

.PHONY: owner-op ## [所有者] 所有者だけが走らせる
owner-op:
	@echo owner

.PHONY: setup-branch-protection-apply ## 保護の設定を書く
setup-branch-protection-apply:
	@echo apply

.PHONY: tag-patch ## タグを打つ
tag-patch:
	@echo tag

.PHONY: setup-aws-login ## 資格情報を取る
setup-aws-login:
	@echo login

.PHONY: setup-bootstrap-admin-identity-init ## identity root を init する
setup-bootstrap-admin-identity-init:
	@echo init

.PHONY: plan-identity ## identity root を plan する
plan-identity: setup-bootstrap-admin-identity-init
	@echo plan

.PHONY: setup-workflows-enable ## workflow を有効にする
.PHONY: setup-sso-login ## 資格情報を取る
.PHONY: setup-host-tools-install ## 道具を入れる

.PHONY: setup-bootstrap-check-account ## bootstrap の profile で読む
setup-bootstrap-check-account:
	@set -eu; unset_env=$$($(call TF_LOCAL,env-unset)); region=$$($(call TF_LOCAL,region "$(TF_BASE)/env/admin/identity")); env $$unset_env AWS_PROFILE=$(TF_BOOTSTRAP_PROFILE) AWS_EC2_METADATA_DISABLED=true $(call RUN_SCRIPT_HOST_ARGS,aws/bootstrap-check) account -project $(TF_LOCAL_PROJECT) -region "$$region" -tf-base "$(TF_BASE)"

.PHONY: setup-bootstrap-verify ## bootstrap の段を読む（PROFILE=<profile> STAGE=<stage>）
setup-bootstrap-verify:
	@set -eu; unset_env=$$($(call TF_LOCAL,env-unset)); region=$$($(call TF_LOCAL,region "$(TF_BASE)/env/admin/identity")); env $$unset_env AWS_PROFILE="$$LOCAL_PROFILE" AWS_EC2_METADATA_DISABLED=true $(call RUN_SCRIPT_HOST_ARGS,aws/bootstrap-check) verify -stage "$(STAGE)" -project $(TF_LOCAL_PROJECT) -region "$$region"$(if $(BOOTSTRAP_EXECUTOR), -executor "$(BOOTSTRAP_EXECUTOR)")$(if $(POLICY_SOURCE), -policy-source "$(POLICY_SOURCE)")$(if $(filter reference,$(POLICY_SOURCE)), -reference-dir "$(TF_POLICY_INPUT)/run")

.PHONY: ci-trail ## CI の run の拒否を引く（RAW=1 で原文）
ci-trail:
	@set -eu; unset_env=$$($(call TF_LOCAL,env-unset)); region=$$($(call TF_LOCAL,region "$(TF_BASE)/env/admin/identity")); env $$unset_env AWS_PROFILE="$$LOCAL_PROFILE" AWS_EC2_METADATA_DISABLED=true $(call RUN_SCRIPT_HOST_ARGS,release/ci-trail) -run "$(RUN)" -attempt "$(ATTEMPT)" -root-region "$$region" -regions-file "$(TF_BASE)/modules/default-regions/outputs.tf"$(if $(SINCE), -since "$(SINCE)")$(if $(MEMBER_PROFILE), -member-profile "$(MEMBER_PROFILE)")$(if $(filter 1,$(RAW)), -raw)

define SETUP_RUN
@echo $(1) $(2)
endef

define SETUP_ACCOUNT_BASELINE_RUN
@echo $(1) $(2) $(3)
endef

define SETUP_DNS_RUN
@echo $(1) $(2)
endef

.PHONY: setup-organization-baseline-member-accounts-check ## メンバーアカウントを読む（IDS=1 で ID を伏せない）
setup-organization-baseline-member-accounts-check:
	$(call SETUP_RUN,member-accounts-check,-usecase "$(SETUP_USECASE)"$(if $(filter 1,$(IDS)), -ids))

.PHONY: setup-organization-baseline-ec2-report ## report を始める（IDS=1 で ReportId を伏せない）
setup-organization-baseline-ec2-report:
	$(call SETUP_RUN,ec2-report,-usecase "$(SETUP_USECASE)" -env "$$SETUP_MEMBER_ENV" -ou "$$SETUP_OU"$(if $(filter 1,$(IDS)), -ids))

.PHONY: setup-account-baseline-default-vpc-check ## 既定の VPC を読む
setup-account-baseline-default-vpc-check:
	$(call SETUP_ACCOUNT_BASELINE_RUN,account-baseline-default-vpc,,/identity)

.PHONY: setup-account-baseline-default-vpc-delete ## 既定の VPC を消す
setup-account-baseline-default-vpc-delete:
	$(call SETUP_ACCOUNT_BASELINE_RUN,account-baseline-default-vpc, -apply,/identity)

.PHONY: setup-dns-zone-signing-check ## 署名を読む
setup-dns-zone-signing-check:
	$(call SETUP_DNS_RUN,dns-signing-check)

.PHONY: ci-apply-dev-workload ## [CI] dev の workload root を apply する
.PHONY: ci-opsapply-dev ## [CI] dev で manifest を実行する
.PHONY: ci-unlock-dev-workload ## [CI] dev の workload root の lock を外す
.PHONY: ci-hold-dev-workload ## [CI] dev の workload root の lock を取って残す
.PHONY: ci-plan-dev-workload ## [CI] dev の workload root を plan する
.PHONY: ops-migrate-local-apply ## [所有者] 手元で manifest を実行する

.PHONY: release-all ## まとめて出す
release-all: ci-apply-dev-workload
	@echo release

.PHONY: pr-plan ## PR の計画を出す（X=<target>）
.PHONY: promotion-order-check ## 昇格の順を検査
.PHONY: pin-images-resolve ## image の digest を解決
.PHONY: tf-providers-lock ## provider の lock を作る
.PHONY: agent-rules-apply ## rules を生成
.PHONY: tf-test ## terraform test を資格情報なしで走らせる

.PHONY: s-only ## S では ask の target を prerequisite に持つ
s-only: setup-branch-protection-apply
	@echo s-only
