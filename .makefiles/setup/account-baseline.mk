## account-baseline の手順書（docs/setup/account-baseline.md）の、人が実行する確認と手順の実行
## （.makefiles/README.md の `setup/`、ADR-0702 決定26・27）。各アカウントで、そのアカウントの profile で行う。
## 端末からの入力を読むので、ホストで起動する（ADR-0504 決定1・3）。

SETUP_ACCOUNT_BASELINE_USECASE = usecases/account-baseline

setup-account-baseline-%: export SETUP_PROFILE = $(call literal_value,PROFILE)
setup-account-baseline-%: export SETUP_ENV = $(call literal_value,ENV)

# $(1)=入口、$(2)=足す引数、$(3)=region を読む root の env の下の path（空なら workload root）。既定の VPC の入口は、
# 立ち上げの間に在る identity root から読む（workload root は立ち上げを閉じた後に足す。docs/setup/member-bootstrap.md）。
# host(aws/setup): aws — 実環境の資格情報で aws を起動する（ADR-0702 決定26）
define SETUP_ACCOUNT_BASELINE_RUN
@set -eu; unset_env=$$($(call TF_LOCAL,env-unset)); region=$$($(call TF_LOCAL,region "$(TF_BASE)/env/$$SETUP_ENV$(3)")); env $$unset_env AWS_PROFILE="$$SETUP_PROFILE" AWS_EC2_METADATA_DISABLED=true $(call RUN_SCRIPT_HOST_ARGS,aws/setup) $(1) -project $(TF_LOCAL_PROJECT) -region "$$region" -env "$$SETUP_ENV" -usecase "$(SETUP_ACCOUNT_BASELINE_USECASE)"$(2)
endef

.PHONY: setup-account-baseline-preflight-check ## 配線の前: Config の service-linked role が無く、Config を置く使うリージョン（provider のリージョンと us-east-1）のそれぞれに recorder と delivery channel が無い（PROFILE=<そのアカウントの profile> ENV=<env>）
setup-account-baseline-preflight-check:
	$(call SETUP_ACCOUNT_BASELINE_RUN,account-baseline-preflight-check)

.PHONY: setup-account-baseline-security-contact ## 配線の前: 代替の連絡先の parameter を、伏せて打ち込んだ値で置く（PROFILE=<profile> ENV=<env>）
setup-account-baseline-security-contact:
	$(call SETUP_ACCOUNT_BASELINE_RUN,account-baseline-security-contact)

.PHONY: setup-account-baseline-default-vpc-check ## 既定の VPC の削除の前後: 既定で有効な全リージョンの既定の VPC と依存を読み、消すリージョン・書かないリージョン・読めないリージョンを出す。書かない（PROFILE=<profile> ENV=<env>）
setup-account-baseline-default-vpc-check:
	$(call SETUP_ACCOUNT_BASELINE_RUN,account-baseline-default-vpc,,/identity)

.PHONY: setup-account-baseline-default-vpc-delete ## 既定の VPC の一度だけの削除: 依存の無いリージョンの既定の subnet・IGW・既定の VPC を、打ち込みの後に消して読み直す（PROFILE=<EC2 に書ける profile。メンバーは break-glass> ENV=<env>）
setup-account-baseline-default-vpc-delete:
	$(call SETUP_ACCOUNT_BASELINE_RUN,account-baseline-default-vpc, -apply,/identity)
