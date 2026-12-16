## ops-ledger の手順書（docs/setup/ops-ledger.md）の、人が実行する確認（.makefiles/README.md の `setup/`、ADR-0702 決定26）。
## log-archive の記録の鍵と Bucket を読み取りだけで確かめる。scripts/setup を起動するので、ホストで起動する
## （ADR-0504 決定1・3）。

# 記録の Bucket を呼ぶ workload root。region はその provider の region で、retention_days はその module の字面から読む。
SETUP_OPS_LEDGER_ROOT = env/log-archive

setup-ops-ledger-%: export SETUP_PROFILE = $(call literal_value,PROFILE)

.PHONY: setup-ops-ledger-stage2-check ## identity root の段2 の前: 記録の鍵の alias が Enabled の鍵を指し、Key Policy が log-archive のほかの env のアカウントの root に alias を指した DescribeKey だけを許し、記録の Bucket の既定の保持が COMPLIANCE・retention_days の日数（PROFILE=<log-archive の read-only の profile>）
setup-ops-ledger-stage2-check:
	@set -eu; unset_env=$$($(call TF_LOCAL,env-unset)); region=$$($(call TF_LOCAL,region "$(TF_BASE)/$(SETUP_OPS_LEDGER_ROOT)")); env $$unset_env AWS_PROFILE="$$SETUP_PROFILE" AWS_EC2_METADATA_DISABLED=true $(call RUN_SCRIPT_HOST_ARGS,setup) ops-ledger-stage2-check -project $(TF_LOCAL_PROJECT) -region "$$region" -usecase "$(SETUP_OPS_LEDGER_ROOT)"
