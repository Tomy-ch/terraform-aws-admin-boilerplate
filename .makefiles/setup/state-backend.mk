## state-backend の旧の出力の鍵の退役（docs/setup/organization-baseline.md の 3.12 の「旧の出力の鍵を退役する」）の、人が実行する入口
## （.makefiles/README.md の `setup/`、ADR-0702 決定26・27）。6つの env のアカウントを1回で回し、組の確かめと、env ごとの
## region（identity root の provider）と profile での繰り返しは setup の入口が持つ。端末からの入力を読むので、ホストで起動する
## （ADR-0504 決定1・3）。

SETUP_STATE_BACKEND_USECASE = usecases/state-backend

setup-state-backend-output-key-%: export SETUP_PROFILES = $(call literal_value,PROFILES)
setup-state-backend-output-key-retire: export SETUP_READ_PROFILES = $(call literal_value,READ_PROFILES)
setup-state-backend-output-key-retire: export SETUP_EVIDENCE = $(call literal_value,EVIDENCE)

# $(1)=入口 $(2)=入口に足す引数
# host(aws/setup): aws — 実環境の資格情報で aws を起動する（ADR-0702 決定26）
define SETUP_STATE_BACKEND_RUN
@set -eu; unset_env=$$($(call TF_LOCAL,env-unset)); env $$unset_env AWS_EC2_METADATA_DISABLED=true $(call RUN_SCRIPT_HOST_ARGS,aws/setup) $(1) -project $(TF_LOCAL_PROJECT) -usecase "$(SETUP_STATE_BACKEND_USECASE)" -profiles "$$SETUP_PROFILES" $(2)
endef

# $(1)=変数の名前。1 か無しだけを受け、ほかの値は打つ前に落とす。
SETUP_STATE_BACKEND_FLAG = $(if $(and $(call literal_value,$(1)),$(filter-out _1_,_$(strip $(call literal_value,$(1)))_)),$(error $(1) は 1 か無しです))

.PHONY: setup-state-backend-output-key-versions ## 旧の出力の鍵の版の照合（読むだけ）: 18の出力の Bucket の既定の鍵と全版の鍵を読み、旧の出力の鍵の版が無いことを判定する。REQUIRE_SWITCHED=1 なら払い出しの Bucket の既定の鍵が払い出しの state の鍵であること（予約の前）を求める（PROFILES="admin=<read-only の profile> security=... log-archive=... dev=... stg=... prd=..." [REQUIRE_SWITCHED=1]）
setup-state-backend-output-key-versions:
	$(call SETUP_STATE_BACKEND_RUN,state-backend-output-key-versions,$(call SETUP_STATE_BACKEND_FLAG,REQUIRE_SWITCHED)$(if $(call literal_value,REQUIRE_SWITCHED),-require-switched))

.PHONY: setup-state-backend-output-key-retire ## 旧の出力の鍵9本の退役（break-glass）: 全 env の前提を読んでから、APPLY=1 のときだけ削除を予約し alias を消す。EVIDENCE の統括の記録は形と揃いだけを確かめ、記録が事実であることは確かめない（gh を起動しない）（PROFILES="<env>=<break-glass の profile> ..." READ_PROFILES="<env>=<read-only の profile> ..." EVIDENCE=<記録の file> [APPLY=1]）
setup-state-backend-output-key-retire:
	$(call SETUP_STATE_BACKEND_RUN,state-backend-output-key-retire,-read-profiles "$$SETUP_READ_PROFILES" -evidence "$$SETUP_EVIDENCE"$(call SETUP_STATE_BACKEND_FLAG,APPLY)$(if $(call literal_value,APPLY), -apply))
