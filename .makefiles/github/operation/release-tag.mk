## リリースタグの設定とリリースノートの設定コマンド
# 手順の実体は scripts/release。取り消しの効かない操作を含み、分岐を実地で確かめるには
# 本当にリリースするしかないため、手順と中止条件をシェルに置かない。
# git / gh はホストの認証情報を使うのでツールランナーは経由しない。
# タグの前に、基点の先頭の commit を固定し、scheduled-verify を基点で、drift を既定のブランチで起動して待ち（約20〜30分）、
# 管理側の usecase ごとの必須の検査の記録が達成でなければタグを打たない（ADR-0601 決定25。手順は docs/setup/release.md）。

.PHONY: tag-patch ## 必須の検査の記録が達成ならリリースタグ(vX.Y.Z+1)を作成
.PHONY: tag-minor ## 必須の検査の記録が達成ならリリースタグ(vX.Y+1.0)を作成
.PHONY: tag-major ## 必須の検査の記録が達成ならリリースタグ(vX+1.0.0)を作成
.PHONY: tag-version ## 必須の検査の記録が達成なら指定の版でリリースタグを作成 (VERSION=vX.Y.Z。タグが無い初回はこちら)
.PHONY: tag-resume ## 打ったタグの Release と記録の asset の欠けを足す (VERSION=vX.Y.Z。タグは打ち直さない)

RELEASE_TOOL = $(call RUN_SCRIPT_HOST,release,$(1))

tag-patch:
	@$(call RELEASE_TOOL,tag -bump patch)

tag-minor:
	@$(call RELEASE_TOOL,tag -bump minor)

tag-major:
	@$(call RELEASE_TOOL,tag -bump major)

# 環境に残った VERSION で取り消しの効かないタグを打たないため、コマンドラインの VERSION だけを渡す。
tag-version: export RELEASE_TAG_VERSION = $(if $(filter command line,$(origin VERSION)),$(VERSION))
tag-version:
	@$(call RELEASE_TOOL,tag -version "$$RELEASE_TAG_VERSION")

# tag-version と同じく、コマンドラインの VERSION だけを渡す。
tag-resume: export RELEASE_TAG_VERSION = $(if $(filter command line,$(origin VERSION)),$(VERSION))
tag-resume:
	@$(call RELEASE_TOOL,tag -resume "$$RELEASE_TAG_VERSION")
