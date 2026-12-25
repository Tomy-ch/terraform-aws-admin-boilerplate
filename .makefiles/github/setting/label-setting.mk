## GHのラベルを操作する
##
## 判定と GitHub への書き込みは scripts/repo/repo-settings が持つ（宛先と資格情報は repo-settings.mk の REPO_SETTINGS_REMOTE）。
.PHONY: setup-labels-create ## .github/settings/labels.json に基づいてラベルを作成
.PHONY: setup-labels-delete-all ## すべてのラベルを削除（既存ラベル含む）

setup-labels-delete-all:
	@$(call REPO_SETTINGS_REMOTE,delete-labels)

setup-labels-create:
	@$(call REPO_SETTINGS_REMOTE,create-labels)
