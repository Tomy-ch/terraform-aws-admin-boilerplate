## リポジトリの保護設定（ruleset、environment、Private Vulnerability Reporting）の宣言・適用・突合
##
## 判定は scripts/repo/repo-settings が持つ。apply-* は GitHub の実態を書き換えるので、管理者の資格情報を
## 持つ人が実行する（ADR-0603 決定30）。突合（drift）は読み取りの権限だけで動く（ADR-0603 決定6）。
.PHONY: repo-settings-apply ## branches.json と checks.json から ruleset の宣言（rulesets/）の生成する区間と workflow の起動条件（apply の workflow と印 branch-set の行）を生成
.PHONY: repo-settings-check ## 保護設定の宣言が整合しているか検証（書き換えなし・CI/hook用）
.PHONY: repo-settings-drift ## 保護設定の宣言と GitHub の実態を突き合わせる（読み取りのみ）
.PHONY: setup-branch-protection-apply ## ruleset の宣言（rulesets/）を対象リポジトリの ruleset へ適用（宣言に無い ruleset は消さない）
.PHONY: setup-environments-apply ## environments.json を対象リポジトリの environment へ適用
.PHONY: setup-vulnerability-reporting-apply ## private-vulnerability-reporting.json を対象リポジトリの Private Vulnerability Reporting へ適用
.PHONY: deploy-source-check ## [CI] デプロイブランチへ入る Pull Request の head を検査する（ADR-0603 決定31）
.PHONY: promotion-source-check ## 昇格の merge の前に、出所の検査と線の検証の run の成功を今の応答で照らし、head を固定した merge のコマンドを出す（PR=・HEAD=。先に git fetch）
.PHONY: promotion-reporter-check ## 昇格の merge の後に、required の名前の check の報告元の workflow を、merge の前の宛先の先頭の木の期待で照らす（PR=・HEAD=。先に git fetch）
.PHONY: promotion-lock-gate ## [CI] admin への昇格を1件ずつ受け付ける判定（ADR-0603 決定40〜42）
.PHONY: promotion-lock-merge-check ## admin への merge の直前に、受付の組が今も成り立つかを照らす（PR=・HEAD=）
.PHONY: promotion-order-gate ## [CI] prd への昇格を、先行（develop か staging）の apply の成功で受け付ける判定
.PHONY: promotion-order-check ## prd への merge の前に、先行の apply の成功を今の応答で照らす（PR=・HEAD=）
.PHONY: promotion-egress-gate ## [CI] 昇格を、宛先の env の root が要る egress の宛先を head の job の許可が通すときだけ受け付ける判定
.PHONY: promotion-compat-check ## [CI] 線の Pull Request の merge の木を、各デプロイブランチの先頭の昇格の受付が読めるかを確かめる（ADR-0603 決定50）
.PHONY: ci-changes ## [CI] Pull Request の gate で走るべき検査を決め、GITHUB_OUTPUT の run へ書く（ADR-0603 決定17）
.PHONY: ci-gate ## [CI] Pull Request の gate の判定（ADR-0603 決定17・18）
.PHONY: ci-line-gate ## [CI] 線への push の検証の判定（ADR-0603 決定37・38）
.PHONY: ci-gate-poll ## [CI] Pull Request の gate の判定を、走るべき検査の workflow の run の問い合わせで行う（ADR-0603 決定17・18）
.PHONY: ci-line-poll ## [CI] 線への push の検証の判定を、木の検査の workflow の push の run の問い合わせで行う（ADR-0603 決定37・38）
.PHONY: ci-needs-judge ## [CI] needs のすべての job が success であることの判定
.PHONY: setup-deploy-branch-create ## DEPLOY_ENV のデプロイブランチを、デフォルトブランチの先頭から作る（管理者が bootstrap で1回）
.PHONY: setup-ruleset-delete-undeclared ## 宣言に無い名前の ruleset（RULESET=）を、名前に当たるものがちょうど1件のときだけ消す（管理者の資格情報）
.PHONY: deploy-branch-exists ## DEPLOY_ENV のデプロイブランチが在ることを確かめる（読み取りのみ。bootstrap の段4 の apply の前）

REPO_SETTINGS_REPO ?= $(or $(GITHUB_REPOSITORY),$(shell gh repo view --json nameWithOwner -q .nameWithOwner 2>/dev/null))

# GitHub へ問い合わせる target は、ホストの gh の認証情報を使うためツールランナーを経由しない
# （ツールランナーは GITHUB_TOKEN をコンテナへ渡さない）。CI は GITHUB_TOKEN を自分で置く。
# host(repo/repo-settings): github — GitHub の API で保護設定を読み書きする
REPO_SETTINGS_REMOTE = $(call RUN_SCRIPT_HOST_GITHUB,repo/repo-settings,$(1) -repo=$(REPO_SETTINGS_REPO))

repo-settings-apply:
	@$(call RUN_SCRIPT,repo/repo-settings,apply)

repo-settings-check:
	@$(call RUN_SCRIPT,repo/repo-settings,check)

repo-settings-drift:
	@$(call REPO_SETTINGS_REMOTE,drift)

setup-branch-protection-apply:
	@$(call REPO_SETTINGS_REMOTE,sync -only ruleset)

setup-environments-apply:
	@$(call REPO_SETTINGS_REMOTE,sync -only environments)

setup-vulnerability-reporting-apply:
	@$(call REPO_SETTINGS_REMOTE,sync -only vulnerability-reporting)

# 引数は RUN_SCRIPT_HOST の sh が環境変数から展開する。以降の target も同じ。
# host(repo/repo-settings): git,github — git merge-tree --write-tree で共通の git ディレクトリへ木を書き、GitHub の API で線の検証の run を読む
deploy-source-check:
	@$(call RUN_SCRIPT_HOST_GITHUB,repo/repo-settings,source -repo "$${GITHUB_REPOSITORY:-}" -base "$${BASE_REF:-}" -base-sha "$${BASE_SHA:-}" -head-sha "$${HEAD_SHA:-}" -default "$${DEFAULT_BRANCH:-}",GH_TOKEN)

# 判定は scripts/repo/repo-settings の merge-source と merged-reporters が持つ。
promotion-source-check:
	@$(call REPO_SETTINGS_REMOTE,merge-source -pr "$${PR:-}" -head "$${HEAD:-}")

promotion-reporter-check:
	@$(call REPO_SETTINGS_REMOTE,merged-reporters -pr "$${PR:-}" -head "$${HEAD:-}")

# 入力と出力先は scripts/release/promotion-lock/main.go の gate の説明が持つ。
# host(release/promotion-lock): github — GitHub の API で昇格の状態を読む
promotion-lock-gate:
	@$(call RUN_SCRIPT_HOST_GITHUB,release/promotion-lock,gate,GH_TOKEN)

# 終了コードの意味は scripts/release/promotion-lock/main.go の説明が持つ。
# host(release/promotion-lock): github — GitHub の API で昇格の状態を読む
promotion-lock-merge-check:
	@GITHUB_REPOSITORY="$(REPO_SETTINGS_REPO)" $(call RUN_SCRIPT_HOST_GITHUB,release/promotion-lock,merge-check --pr "$${PR:-}" --head "$${HEAD:-}",GH_TOKEN)

# 入力と出力、終了コードの意味は scripts/release/promotion-order/main.go の説明が持つ。
# host(release/promotion-order): github — GitHub の API で昇格の順を読む
promotion-order-gate:
	@$(call RUN_SCRIPT_HOST_GITHUB,release/promotion-order,gate,GH_TOKEN)

# host(release/promotion-order): github — GitHub の API で昇格の順を読む
promotion-order-check:
	@GITHUB_REPOSITORY="$(REPO_SETTINGS_REPO)" $(call RUN_SCRIPT_HOST_GITHUB,release/promotion-order,check --pr "$${PR:-}" --head "$${HEAD:-}",GH_TOKEN)

# 入力と出力、終了コードの意味は scripts/release/promotion-egress/main.go の説明が持つ。
# host(release/promotion-egress): github — GitHub の API で昇格の通信の宣言を読む
promotion-egress-gate:
	@$(call RUN_SCRIPT_HOST_GITHUB,release/promotion-egress,gate,GH_TOKEN)

# 入力と出力、終了コードの意味は scripts/release/promotion-compat/main.go の説明が持つ。
# host(release/promotion-compat): ci-runner — CI の runner の環境変数から入力を取り、作業木の外の出力のファイルへ書く
promotion-compat-check:
	@$(call RUN_SCRIPT_HOST,release/promotion-compat,check)

# 判定は scripts/release/ci-gate が持つ。
# host(release/ci-gate): ci-runner — CI の runner の環境変数から入力を取り、作業木の外の出力のファイルへ書く
ci-changes:
	@$(call RUN_SCRIPT_HOST,release/ci-gate,changes --merge "$${MERGE_SHA:-}" --head "$${HEAD_SHA:-}" --base-ref "$${BASE_REF:-}" --output "$${GITHUB_OUTPUT:-}")

# host(release/ci-gate): ci-runner — CI の runner の環境変数から入力を取り、作業木の外の出力のファイルへ書く
ci-gate:
	@$(call RUN_SCRIPT_HOST,release/ci-gate,judge --merge "$${MERGE_SHA:-}" --head "$${HEAD_SHA:-}" --base-ref "$${BASE_REF:-}" --summary "$${GITHUB_STEP_SUMMARY:-}")

# host(release/ci-gate): ci-runner — CI の runner の環境変数から入力を取り、作業木の外の出力のファイルへ書く
ci-line-gate:
	@$(call RUN_SCRIPT_HOST,release/ci-gate,line --decl-rev "$${GITHUB_SHA:-}" --event "$${GITHUB_EVENT_NAME:-}" --ref "$${GITHUB_REF:-}" --summary "$${GITHUB_STEP_SUMMARY:-}")

# GITHUB_REPOSITORY・GITHUB_TOKEN・GITHUB_API_URL・GITHUB_RUN_ID は ci-gate が環境変数から読む（ci-line-poll も同じ）。
# host(release/ci-gate): ci-runner — CI の runner の環境変数から入力を取り、作業木の外の出力のファイルへ書く
ci-gate-poll:
	@$(call RUN_SCRIPT_HOST,release/ci-gate,poll --merge "$${MERGE_SHA:-}" --head "$${HEAD_SHA:-}" --base-ref "$${BASE_REF:-}" --summary "$${GITHUB_STEP_SUMMARY:-}")

# host(release/ci-gate): ci-runner — CI の runner の環境変数から入力を取り、作業木の外の出力のファイルへ書く
ci-line-poll:
	@$(call RUN_SCRIPT_HOST,release/ci-gate,line-poll --decl-rev "$${GITHUB_SHA:-}" --event "$${GITHUB_EVENT_NAME:-}" --ref "$${GITHUB_REF:-}" --summary "$${GITHUB_STEP_SUMMARY:-}")

# NEEDS は ci-gate が環境変数から読む。
# host(release/ci-gate): ci-runner — CI の runner の環境変数から入力を取り、作業木の外の出力のファイルへ書く
ci-needs-judge:
	@$(call RUN_SCRIPT_HOST,release/ci-gate,needs --summary "$${GITHUB_STEP_SUMMARY:-}")

# DEPLOY_ENV は人が渡す値。
setup-deploy-branch-create:
	@$(call REPO_SETTINGS_REMOTE,create-deploy-branch -env "$${DEPLOY_ENV:-}")

deploy-branch-exists:
	@$(call REPO_SETTINGS_REMOTE,deploy-branch-exists -env "$${DEPLOY_ENV:-}")

# RULESET は人が渡す値。
setup-ruleset-delete-undeclared:
	@$(call REPO_SETTINGS_REMOTE,delete-ruleset -name "$${RULESET:-}")
