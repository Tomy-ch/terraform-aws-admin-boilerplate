## サービス基盤のリポジトリへの引き渡し（docs/setup/service-handoff.md、repository-wide/ADR-0605 決定7）の、人が実行する入口
## （.makefiles/README.md の `setup/`、ADR-0702 決定26・27）。払い出しを持つ env のアカウントの profile で行い、gh で受け側の
## リポジトリの environment に secret を置く。scripts/aws/setup を起動するので、ホストで起動する（ADR-0504 決定1・3）。

setup-service-handoff-%: export SETUP_PROFILE = $(call literal_value,PROFILE)
setup-service-handoff-%: export SETUP_ENV = $(call literal_value,ENV)
setup-service-handoff-%: export SETUP_REPO = $(call literal_value,REPO)
setup-service-handoff-%: export SETUP_SINCE = $(call literal_value,SINCE)

# $(1)=入口 $(2)=入口に足す引数
# host(aws/setup): github — set と check の共通の入口。どちらも gh で environment の secret を読み書きする（set は加えて aws を起動する）
define SETUP_HANDOFF_RUN
@set -eu; unset_env=$$($(call TF_LOCAL,env-unset)); region=$$($(call TF_LOCAL,region "$(TF_BASE)/env/$$SETUP_ENV/identity")); env $$unset_env AWS_PROFILE="$$SETUP_PROFILE" AWS_EC2_METADATA_DISABLED=true $(call RUN_SCRIPT_HOST_ARGS,aws/setup) $(1) -project $(TF_LOCAL_PROJECT) -region "$$region" -env "$$SETUP_ENV" -repo "$$SETUP_REPO" $(2)
endef

.PHONY: setup-service-handoff-set ## 払い出しの契約の parameter から、受け側の3つの environment に secret を置く（PROFILE=<その env のアカウントの profile> ENV=<env> REPO=<owner>/<受け側のリポジトリ>）
setup-service-handoff-set:
	$(call SETUP_HANDOFF_RUN,service-handoff-set,)

.PHONY: setup-service-handoff-check ## 受け側の3つの environment に、管理する secret（apply は6つ、ほかは5つ）がそろい、set の基準の時刻以後に更新されたことを確かめる（PROFILE=<profile> ENV=<env> REPO=<owner>/<受け側のリポジトリ> SINCE=<set が出した基準の時刻>）
setup-service-handoff-check:
	$(call SETUP_HANDOFF_RUN,service-handoff-check,-since "$$SETUP_SINCE")
