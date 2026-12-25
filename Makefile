.DEFAULT_GOAL := help

# 実行基盤と道具の版
include .makefiles/runner.mk
include .makefiles/versions.mk
include .makefiles/host-tools.mk

# GitHub関連
include .makefiles/github/operation/release-branch.mk
include .makefiles/github/operation/release-tag.mk
include .makefiles/github/operation/apply-revert.mk
include .makefiles/github/operation/pr-plan.mk
include .makefiles/github/setting/github.mk
include .makefiles/github/setting/repo-settings.mk
include .makefiles/github/setting/label-setting.mk
include .makefiles/github/base-branch.mk
include .makefiles/github/lint.mk
include .makefiles/github/commitlint.mk
include .makefiles/github/pin.mk
include .makefiles/github/egress.mk
include .makefiles/github/workflows.mk
include .makefiles/github/operation/sample-remove.mk # remover:line
include .makefiles/github/sonarcloud.mk # sonarcloud:line
# Go言語関連
include .makefiles/go/fmt.mk
include .makefiles/go/golangci-lint.mk
include .makefiles/go/test.mk
# Markdown関連
include .makefiles/markdown/lint.mk
include .makefiles/markdown/makefiles-readme.mk
include .makefiles/agents/codex.mk
include .makefiles/agents/closed-loop.mk
include .makefiles/agents/quiet.mk

# リポジトリの衛生
include .makefiles/hygiene/binary-blob.mk
include .makefiles/hygiene/editorconfig.mk
include .makefiles/hygiene/typos.mk
include .makefiles/hygiene/load-band.mk
include .makefiles/hygiene/host-entry.mk

# セキュリティ関連
include .makefiles/security/trivy.mk
include .makefiles/security/checkov.mk
include .makefiles/security/kics.mk
include .makefiles/security/semgrep.mk
include .makefiles/security/gitleaks.mk
include .makefiles/security/trufflehog.mk
include .makefiles/security/go-cooldown.mk
include .makefiles/security/govulncheck.mk
include .makefiles/security/tool-cooldown.mk
include .makefiles/security/zizmor.mk
# Terraform関連
include .makefiles/terraform/gates.mk
include .makefiles/terraform/infra-code.mk
include .makefiles/terraform/resource-order.mk
include .makefiles/terraform/layer.mk
include .makefiles/terraform/root.mk
include .makefiles/terraform/moved.mk
include .makefiles/terraform/policy-timeout.mk
include .makefiles/terraform/policy.mk
include .makefiles/terraform/check-plan.mk
include .makefiles/terraform/partitions-drift.mk
include .makefiles/terraform/check-sets.mk
include .makefiles/terraform/contact-points.mk
include .makefiles/terraform/operation/local.mk
include .makefiles/terraform/operation/ops-local.mk
include .makefiles/terraform/operation/ci.mk
# 手順書の人の手順
include .makefiles/setup/bootstrap.mk
include .makefiles/setup/organization-baseline.mk
include .makefiles/setup/ops-notification.mk
include .makefiles/setup/dns-zone.mk
include .makefiles/setup/audit-evidence.mk
include .makefiles/setup/ops-ledger.mk
include .makefiles/setup/account-baseline.mk
include .makefiles/setup/finops.mk
include .makefiles/setup/security-tooling.mk
include .makefiles/setup/service-handoff.mk
override AI_QUIET_EXCLUDE += setup-%
include .makefiles/setup/state-backend.mk
# Docker関連
include .makefiles/docker/lint.mk
include .makefiles/docker/pin.mk
include .makefiles/docker/node-tools.mk
include .makefiles/python/tools.mk

# GitHub関連
include .makefiles/github/operation/setup-repository.mk

override AI_QUIET_EXCLUDE += help

.PHONY: help
# host(lint/makefiles-readme): terminal — 一覧の表示だけを扱う。既定の goal なので docker に依らせない
help:
	@$(call RUN_SCRIPT_HOST,lint/makefiles-readme,help)
