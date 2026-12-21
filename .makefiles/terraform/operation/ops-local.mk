## ops-migrate の手元の経路（ADR-0606 決定19）の入口。所有者だけが、ホストで起動する（AGENTS.md のトリップワイヤ8、ADR-0606
## 決定20）。資格情報は2つの段に分ける。1つ目の段は、break-glass の IAM user の profile（PROFILE）で、その env の
## アカウントの break-glass の role を AWS CLI で引き受け、RoleSessionName を実行 ID にした出力を 0600 のファイルへ排他で
## 書く。2つ目の段の ops-migrate は、人の設定を読まずに、そのファイルだけを読む（機構は外部のプログラムを起動しない。決定7）。
## 資格情報は段と試行ごとに取り直す（同じ access key の照合の窓が重なると、照合が段と試行を分けられない）。

OPS_LOCAL_DIR := tmp/ops-local

# 人が渡す値はレシピの本文に埋めず、字面のまま環境変数で渡す。
ops-migrate-local-%: export OPS_LOCAL_PROFILE = $(call literal_value,PROFILE)
ops-migrate-local-%: export OPS_LOCAL_ENV = $(call literal_value,ENV)
ops-migrate-local-%: export OPS_LOCAL_ACCOUNT = $(call literal_value,ACCOUNT)
ops-migrate-local-%: export OPS_LOCAL_PARTITION = $(or $(call literal_value,PARTITION),aws)
ops-migrate-local-%: export OPS_LOCAL_EXECUTION_ID = $(call literal_value,EXECUTION_ID)
ops-migrate-local-%: export OPS_LOCAL_LEDGER_BUCKET = $(call literal_value,LEDGER_BUCKET)
ops-migrate-local-%: export OPS_LOCAL_REGION = $(call literal_value,REGION)
ops-migrate-local-%: export OPS_LOCAL_REGIONS = $(call literal_value,REGIONS)
ops-migrate-local-%: export OPS_LOCAL_MIGRATION = $(call literal_value,MIGRATION)
ops-migrate-local-%: export OPS_LOCAL_TRIGGER = $(call literal_value,TRIGGER)
ops-migrate-local-%: export OPS_LOCAL_TRIGGER_BASIS = $(call literal_value,TRIGGER_BASIS)
ops-migrate-local-%: export OPS_LOCAL_REPOSITORY = $(call literal_value,REPO)
ops-migrate-local-%: export OPS_LOCAL_MANIFEST_KEY = $(call literal_value,MANIFEST_KEY)
ops-migrate-local-%: export OPS_LOCAL_DIGEST = $(call literal_value,DIGEST)
ops-migrate-local-%: export OPS_LOCAL_VERSION_ID = $(call literal_value,VERSION_ID)
ops-migrate-local-%: export OPS_LOCAL_STOP_AFTER_ACCEPT = $(call literal_value,STOP_AFTER_ACCEPT)
ops-migrate-local-%: export OPS_LOCAL_LEDGER_KEY_ARN = $(call literal_value,LEDGER_KEY_ARN)
ops-migrate-local-%: export OPS_LOCAL_CREDENTIALS = $(call literal_value,CREDENTIALS)

OPS_LOCAL_ROLE_ARN = arn:$$OPS_LOCAL_PARTITION:iam::$$OPS_LOCAL_ACCOUNT:role/break-glass/$(TF_LOCAL_PROJECT)-break-glass
OPS_LOCAL_COMMON = -local "$$cred" -project $(TF_LOCAL_PROJECT) -env "$$OPS_LOCAL_ENV" -role-arn "$(OPS_LOCAL_ROLE_ARN)" -execution-id "$$OPS_LOCAL_EXECUTION_ID" -control $(OPS_CONTROL) -ledger-bucket "$$OPS_LOCAL_LEDGER_BUCKET" -region "$$OPS_LOCAL_REGION"

# $(1)=段の名前 $(2)=ops-migrate の副コマンドと引数 $(3)=資格情報のファイルを残すなら 1。1つ目の段で資格情報を取り、
# 2つ目の段を起動する。残さないファイルは、成否によらず消す。
define OPS_LOCAL_RUN
@$(call BUILD_SCRIPT_HOST,ops-migrate)
@set -eu; \
	for v in OPS_LOCAL_PROFILE OPS_LOCAL_ENV OPS_LOCAL_ACCOUNT OPS_LOCAL_EXECUTION_ID OPS_LOCAL_LEDGER_BUCKET OPS_LOCAL_REGION; do \
		eval "test -n \"\$${$$v}\"" || { echo "❌ $$v（make の変数は OPS_LOCAL_ を外した名前）が空です" >&2; exit 2; }; \
	done; \
	unset_env=$$($(call TF_LOCAL,env-unset)); \
	dir="$(OPS_LOCAL_DIR)/$$OPS_LOCAL_EXECUTION_ID"; mkdir -p "$$dir"; chmod 700 "$(OPS_LOCAL_DIR)" "$$dir"; \
	cred="$$dir/$(1)-$$(date -u +%Y%m%dT%H%M%SZ).json"; \
	$(if $(filter 1,$(3)),,trap 'rm -f "$$cred"' EXIT;) \
	( umask 077; set -C; env $$unset_env $(AWS_BIN) sts assume-role --profile "$$OPS_LOCAL_PROFILE" --role-arn "$(OPS_LOCAL_ROLE_ARN)" --role-session-name "$$OPS_LOCAL_EXECUTION_ID" --duration-seconds 3600 --output json > "$$cred" ); \
	$(if $(filter 1,$(3)),echo "資格情報のファイル: $$cred（照合の後に消す）";) \
	env $$unset_env ./$(SCRIPT_BIN)/ops-migrate $(2)
endef

.PHONY: ops-migrate-local-plan ## [所有者] 手元の経路: break-glass の role で移行のファイルを plan し、manifest を記録の Bucket に置く（PROFILE=<break-glass の user の profile> ENV= ACCOUNT= EXECUTION_ID= LEDGER_BUCKET= REGION= REGIONS= MIGRATION= TRIGGER=<scp-denied|ci-unreachable|adoption-test> TRIGGER_BASIS= REPO=<owner>/<repo>）
ops-migrate-local-plan:
	$(call OPS_LOCAL_RUN,plan,plan $(OPS_LOCAL_COMMON) -regions "$$OPS_LOCAL_REGIONS" -allowed-regions-file "$(TF_BASE)/modules/default-regions/outputs.tf" -migration "$$OPS_LOCAL_MIGRATION" -apply-role-arn "$(OPS_LOCAL_ROLE_ARN)" -repository "$$OPS_LOCAL_REPOSITORY" -commit "$$(git rev-parse HEAD)" -trigger "$$OPS_LOCAL_TRIGGER" -trigger-basis "$$OPS_LOCAL_TRIGGER_BASIS",)

.PHONY: ops-migrate-local-apply ## [所有者] 手元の経路: 新しい資格情報で、承認した digest と版 ID の manifest を、確認の打ち込みの後に実行する。採用の試験では STOP_AFTER_ACCEPT=<行> で受理の直後に止め、資格情報のファイルを残す（PROFILE= ENV= ACCOUNT= EXECUTION_ID= LEDGER_BUCKET= REGION= REPO= MANIFEST_KEY= DIGEST= VERSION_ID=）
ops-migrate-local-apply:
	$(call OPS_LOCAL_RUN,apply,apply $(OPS_LOCAL_COMMON) -manifest-key "$$OPS_LOCAL_MANIFEST_KEY" -digest "$$OPS_LOCAL_DIGEST" -version-id "$$OPS_LOCAL_VERSION_ID" -repository "$$OPS_LOCAL_REPOSITORY" $${OPS_LOCAL_STOP_AFTER_ACCEPT:+-stop-after-accept "$$OPS_LOCAL_STOP_AFTER_ACCEPT"},$(if $(call literal_value,STOP_AFTER_ACCEPT),1))

.PHONY: ops-migrate-local-verify ## [所有者] 手元の経路: 新しい資格情報で、CloudTrail の管理 event を記録と照らす。apply の終わりから15分以上たってから起動する（PROFILE= ENV= ACCOUNT= EXECUTION_ID= LEDGER_BUCKET= REGION= MANIFEST_KEY= LEDGER_KEY_ARN=）
ops-migrate-local-verify:
	$(call OPS_LOCAL_RUN,verify,verify $(OPS_LOCAL_COMMON) -manifest-key "$$OPS_LOCAL_MANIFEST_KEY" -ledger-key-arn "$$OPS_LOCAL_LEDGER_KEY_ARN",)

.PHONY: ops-migrate-local-outside-request ## [所有者] 採用の試験: 止めた apply の資格情報で、機構を通らない読み取り（sns list-topics）を1つ送る。照合がそれを承認行の無い要求として挙げることを見る（CREDENTIALS=<apply が残したファイル> REGION=）
ops-migrate-local-outside-request:
	@set -eu; test -n "$$OPS_LOCAL_CREDENTIALS" && test -f "$$OPS_LOCAL_CREDENTIALS" || { echo "❌ CREDENTIALS に apply が残した資格情報のファイルを渡してください" >&2; exit 2; }; \
	test -n "$$OPS_LOCAL_REGION" || { echo "❌ REGION が空です" >&2; exit 2; }; \
	unset_env=$$($(call TF_LOCAL,env-unset)); \
	AWS_ACCESS_KEY_ID=$$(jq -er .Credentials.AccessKeyId "$$OPS_LOCAL_CREDENTIALS") \
	AWS_SECRET_ACCESS_KEY=$$(jq -er .Credentials.SecretAccessKey "$$OPS_LOCAL_CREDENTIALS") \
	AWS_SESSION_TOKEN=$$(jq -er .Credentials.SessionToken "$$OPS_LOCAL_CREDENTIALS") \
	env $$unset_env AWS_ACCESS_KEY_ID="$$AWS_ACCESS_KEY_ID" AWS_SECRET_ACCESS_KEY="$$AWS_SECRET_ACCESS_KEY" AWS_SESSION_TOKEN="$$AWS_SESSION_TOKEN" AWS_CONFIG_FILE=/dev/null AWS_SHARED_CREDENTIALS_FILE=/dev/null AWS_EC2_METADATA_DISABLED=true \
		$(AWS_BIN) sns list-topics --region "$$OPS_LOCAL_REGION" --query 'length(Topics)' --output text >/dev/null; \
	echo "✅ 機構を通らない読み取りを1つ送りました（$$(date -u +%Y-%m-%dT%H:%M:%SZ)）。照合は、その event を承認行の無い要求として挙げるはずです"
