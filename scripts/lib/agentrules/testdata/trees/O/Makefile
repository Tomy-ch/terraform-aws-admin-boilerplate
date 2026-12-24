# テスト用の木 O。setup- へ改名する前の宣言を持つ（改名の前の木を読む guard の fixture）。sso-login は説明の無い
# 明示の規則で、bootstrap-all はそれを prerequisite に持つ。

override AI_QUIET_PREFIX := ai-

.PHONY: .ai-quiet-always
$(AI_QUIET_PREFIX)%: .ai-quiet-always
	@echo quiet $*

.PHONY: enable-workflows ## disabled_fork 状態のワークフローを一括で有効化します
enable-workflows:
	@echo enable

.PHONY: bootstrap-verify ## bootstrap の段を読む（PROFILE=<profile> STAGE=<stage>）
bootstrap-verify:
	@echo verify

.PHONY: host-tools-install ## ホストで実行する道具を mise.toml の版で導入
host-tools-install:
	@echo install

.PHONY: lint ## 検査
lint:
	@echo lint

sso-login:
	@echo login

.PHONY: bootstrap-all ## まとめて
bootstrap-all: sso-login
	@echo all
