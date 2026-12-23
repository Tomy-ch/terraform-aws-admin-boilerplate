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

.PHONY: apply-branch-protection ## 保護の設定を書く
apply-branch-protection:
	@echo apply

.PHONY: tag-patch ## タグを打つ
tag-patch:
	@echo tag

.PHONY: aws-login ## 資格情報を取る
aws-login:
	@echo login

.PHONY: init-admin-identity ## identity root を init する
init-admin-identity:
	@echo init

.PHONY: plan-admin-identity ## identity root を plan する
plan-admin-identity: init-admin-identity
	@echo plan

.PHONY: enable-workflows ## workflow を有効にする
.PHONY: sso-login ## 資格情報を取る
.PHONY: bootstrap-check-account ## bootstrap の profile で読む
.PHONY: host-tools-install ## 道具を入れる

.PHONY: bootstrap-verify ## bootstrap の段を読む（PROFILE=<profile> STAGE=<stage>）
bootstrap-verify:
	@echo verify

.PHONY: ci-trail ## CI の run の拒否を引く（RAW=1 で原文）
ci-trail:
	@echo trail$(if $(filter 1,$(RAW)), -raw)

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

.PHONY: setup-account-baseline-default-vpc-check ## 既定の VPC を読む
setup-account-baseline-default-vpc-check:
	$(call SETUP_ACCOUNT_BASELINE_RUN,account-baseline-default-vpc,,/identity)

.PHONY: setup-account-baseline-default-vpc-delete ## 既定の VPC を消す
setup-account-baseline-default-vpc-delete:
	$(call SETUP_ACCOUNT_BASELINE_RUN,account-baseline-default-vpc, -apply,/identity)

.PHONY: setup-dns-zone-signing-check ## 署名を読む
setup-dns-zone-signing-check:
	$(call SETUP_DNS_RUN,dns-signing-check)

.PHONY: pr-plan ## PR の計画を出す（X=<target>）
.PHONY: promotion-order-check ## 昇格の順を検査
.PHONY: pin-images-resolve ## image の digest を解決
.PHONY: tf-providers-lock ## provider の lock を作る
.PHONY: codex-rules-apply ## rules を生成
.PHONY: tf-test ## terraform test を資格情報なしで走らせる
