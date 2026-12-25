## ops-ledger の手順書（docs/setup/ops-ledger.md）と ops-migrate の手順書（docs/setup/ops-migrate.md）の、人が実行する確認と
## 手順の実行（.makefiles/README.md の `setup/`、ADR-0702 決定26）。log-archive の記録の鍵と Bucket を読み取りだけで確かめ、
## その値を ops の environment の secret に置く。scripts/aws/setup を起動するので、ホストで起動する（ADR-0504 決定1・3）。

# 記録の Bucket を呼ぶ workload root。region はその provider の region で、retention_days はその module の字面から読む。
SETUP_OPS_LEDGER_ROOT = env/log-archive

# 人が渡す値はレシピの本文に埋めず、字面のまま環境変数で渡す。
setup-ops-ledger-%: export SETUP_PROFILE = $(call literal_value,PROFILE)
setup-ops-ledger-%: export SETUP_ENVIRONMENTS = $(call literal_value,ENVIRONMENTS)
setup-ops-ledger-%: export SETUP_REPO = $(call literal_value,REPO)

# $(1)=入口 $(2)=入口に足す引数
# host(aws/setup): aws — 実環境の資格情報で aws を起動する（ADR-0702 決定26）
define SETUP_OPS_LEDGER_RUN
@set -eu; unset_env=$$($(call TF_LOCAL,env-unset)); region=$$($(call TF_LOCAL,region "$(TF_BASE)/$(SETUP_OPS_LEDGER_ROOT)")); env $$unset_env AWS_PROFILE="$$SETUP_PROFILE" AWS_EC2_METADATA_DISABLED=true $(call RUN_SCRIPT_HOST_ARGS,aws/setup) $(1) -project $(TF_LOCAL_PROJECT) -region "$$region" $(2)
endef

.PHONY: setup-ops-ledger-stage2-check ## identity root の段2 の前: 記録の鍵の alias が Enabled の鍵を指し、Key Policy が local ops_envs の log-archive のほかの env のアカウントの root に alias を指した DescribeKey だけを許し、記録の Bucket の既定の保持が COMPLIANCE・retention_days の日数（PROFILE=<log-archive の read-only の profile>）
setup-ops-ledger-stage2-check:
	$(call SETUP_OPS_LEDGER_RUN,ops-ledger-stage2-check,-usecase "$(SETUP_OPS_LEDGER_ROOT)")

.PHONY: setup-ops-ledger-env-secrets ## ops-migrate の CI の経路: ops の environment に secret OPS_LEDGER_BUCKET（照合の environment には OPS_LEDGER_KEY_ARN も）を、log-archive の記録の Bucket の名前と、鍵の alias が指す鍵から置く。在れば書かない（PROFILE=<log-archive の read-only の profile> ENVIRONMENTS=<env>-ops-<plan|apply|verify>[,...] REPO=<owner>/<repo>、置き直すなら REPLACE=1）
setup-ops-ledger-env-secrets:
	$(call SETUP_OPS_LEDGER_RUN,ops-ledger-env-secrets,-environments "$$SETUP_ENVIRONMENTS" -repo "$$SETUP_REPO"$(if $(REPLACE),$(if $(filter 1,$(REPLACE)), -replace,$(error REPLACE は 1 のときだけ効きます))))
